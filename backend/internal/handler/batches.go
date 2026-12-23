package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"

	"chainproof/backend/internal/chain"
	"chainproof/backend/internal/merkle"
	"chainproof/backend/internal/model"
)

type prepareBatchRequest struct {
	AssignmentID  *uint      `json:"assignmentId"`
	SubmissionIDs []uint     `json:"submissionIds"`
	From          *time.Time `json:"from"`
	To            *time.Time `json:"to"`
	Range         *struct {
		From *time.Time `json:"from"`
		To   *time.Time `json:"to"`
	} `json:"range"`
}

type confirmBatchRequest struct {
	TxHash   string          `json:"txHash" binding:"required"`
	Root     string          `json:"root" binding:"required"`
	Manifest merkle.Manifest `json:"manifest" binding:"required"`
}

type verifyBatchRequest struct {
	SubmissionID *uint    `json:"submissionId"`
	Leaf         string   `json:"leaf"`
	Proof        []string `json:"proof"`
}

func (s *Server) prepareBatch(c *gin.Context) {
	var request prepareBatchRequest
	if c.Request.ContentLength > 0 {
		if !bindJSON(c, &request) {
			return
		}
	}

	query := s.readDB.Model(&model.Submission{})
	if request.AssignmentID != nil {
		query = query.Where("assignment_id = ?", *request.AssignmentID)
	}
	if len(request.SubmissionIDs) > 0 {
		query = query.Where("id IN ?", request.SubmissionIDs)
	}
	from, to := request.From, request.To
	if request.Range != nil {
		if request.Range.From != nil {
			from = request.Range.From
		}
		if request.Range.To != nil {
			to = request.Range.To
		}
	}
	if from != nil {
		query = query.Where("datetime(block_time) >= datetime(?)", sqliteUTCString(*from))
	}
	if to != nil {
		query = query.Where("datetime(block_time) <= datetime(?)", sqliteUTCString(*to))
	}

	var submissions []model.Submission
	if err := query.Order("chain_submission_id ASC").Find(&submissions).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询留证记录失败")
		return
	}
	if len(submissions) == 0 {
		fail(c, http.StatusBadRequest, 40001, "没有可锚定的留证记录")
		return
	}

	missingAssignIDs := make([]uint, 0)
	seenAssignIDs := make(map[uint]struct{})
	for _, submission := range submissions {
		if submission.ChainAssignmentID == 0 && submission.AssignmentID != 0 {
			if _, ok := seenAssignIDs[submission.AssignmentID]; !ok {
				seenAssignIDs[submission.AssignmentID] = struct{}{}
				missingAssignIDs = append(missingAssignIDs, submission.AssignmentID)
			}
		}
	}
	assignChainMap := make(map[uint]uint64, len(missingAssignIDs))
	if len(missingAssignIDs) > 0 {
		var assignments []model.Assignment
		if err := s.readDB.Select("id", "chain_assignment_id").Where("id IN ?", missingAssignIDs).Find(&assignments).Error; err == nil {
			for _, a := range assignments {
				assignChainMap[a.ID] = a.ChainAssignmentID
			}
		}
	}

	entries := make([]merkle.Entry, 0, len(submissions))
	for _, submission := range submissions {
		chainAssignmentID := submission.ChainAssignmentID
		if chainAssignmentID == 0 && submission.AssignmentID != 0 {
			chainAssignmentID = assignChainMap[submission.AssignmentID]
		}
		if chainAssignmentID == 0 {
			fail(c, http.StatusBadRequest, 40001, fmt.Sprintf("留证记录 #%d 缺少链上成果任务编号，请等待索引同步", submission.ChainSubmissionID))
			return
		}
		if submission.BlockTime.IsZero() {
			fail(c, http.StatusBadRequest, 40001, fmt.Sprintf("留证记录 #%d 缺少区块时间，请等待索引同步", submission.ChainSubmissionID))
			return
		}
		if !hashPattern.MatchString(submission.FileHash) {
			fail(c, http.StatusBadRequest, 40001, fmt.Sprintf("留证记录 #%d 的文件哈希格式不正确", submission.ChainSubmissionID))
			return
		}
		if !common.IsHexAddress(submission.Submitter) {
			fail(c, http.StatusBadRequest, 40001, fmt.Sprintf("留证记录 #%d 的留证者地址不正确", submission.ChainSubmissionID))
			return
		}

		timestamp := uint64(submission.BlockTime.Unix())

		entries = append(entries, merkle.Entry{
			SubmissionID: submission.ChainSubmissionID,
			AssignmentID: chainAssignmentID,
			FileHash:     [32]byte(common.HexToHash(submission.FileHash)),
			Submitter:    common.HexToAddress(submission.Submitter),
			Timestamp:    timestamp,
		})
	}

	root, layers, err := merkle.Build(entries)
	if err != nil {
		fail(c, http.StatusBadRequest, 40001, "构造 Merkle 树失败: "+err.Error())
		return
	}

	manifestEntries := make([]merkle.ManifestEntry, len(submissions))
	for i, submission := range submissions {
		proof := merkle.Proof(layers, i)
		proofHex := make([]string, len(proof))
		for j, item := range proof {
			proofHex[j] = item.Hex()
		}
			manifestEntries[i] = merkle.ManifestEntry{
				SubmissionID: submission.ChainSubmissionID,
				AssignmentID: entries[i].AssignmentID,
				FileName:     submission.FileName,
				FileHash:     submission.FileHash,
				Submitter:    submission.Submitter,
				Timestamp:    entries[i].Timestamp,
				Leaf:         layers[0][i].Hex(),
				Proof:        proofHex,
			}
	}

	manifest := merkle.Manifest{
		Version:   1,
		Root:      root.Hex(),
		Count:     len(entries),
		CreatedAt: time.Now(),
		Entries:   manifestEntries,
	}

	respondOK(c, gin.H{
		"root":        root.Hex(),
		"count":       len(entries),
		"manifest":    manifest,
		"submissions": submissions,
	})
}

func (s *Server) confirmBatch(c *gin.Context) {
	if s.chain == nil {
		fail(c, http.StatusBadGateway, 50201, "链客户端未配置，无法验证批次交易")
		return
	}

	var request confirmBatchRequest
	if !bindJSONWithLimit(c, &request, largeMaxJSONBytes) {
		return
	}
	if !isTxHash(request.TxHash) {
		fail(c, http.StatusBadRequest, 40001, "交易哈希格式不正确")
		return
	}
	if len(request.Manifest.Entries) == 0 {
		fail(c, http.StatusBadRequest, 40001, "批次清单不能为空")
		return
	}
	if len(request.Manifest.Entries) != request.Manifest.Count {
		fail(c, http.StatusBadRequest, 40001, "清单数量与条目数不一致")
		return
	}

	// 先在本地校验格式与 Merkle 根（KI-21），无效清单不浪费链上 RPC。
	entries := make([]merkle.Entry, len(request.Manifest.Entries))
	for i, item := range request.Manifest.Entries {
		if item.SubmissionID == 0 || item.AssignmentID == 0 || item.Timestamp == 0 {
			fail(c, http.StatusBadRequest, 40001, "清单条目缺少 submissionId、assignmentId 或 timestamp")
			return
		}
		if !hashPattern.MatchString(item.FileHash) {
			fail(c, http.StatusBadRequest, 40001, "清单条目 fileHash 格式不正确")
			return
		}
		if !common.IsHexAddress(item.Submitter) {
			fail(c, http.StatusBadRequest, 40001, "清单条目 submitter 地址格式不正确")
			return
		}
		entries[i] = merkle.Entry{
			SubmissionID: item.SubmissionID,
			AssignmentID: item.AssignmentID,
			FileHash:     common.HexToHash(item.FileHash),
			Submitter:    common.HexToAddress(item.Submitter),
			Timestamp:    item.Timestamp,
		}
	}

	rebuiltRoot, layers, err := merkle.Build(entries)
	if err != nil {
		fail(c, http.StatusBadRequest, 40001, "重建 Merkle 树失败: "+err.Error())
		return
	}
	if !strings.EqualFold(rebuiltRoot.Hex(), request.Root) {
		fail(c, http.StatusBadRequest, 40001, "清单重建的 Merkle Root 与链上不一致")
		return
	}

	cacheGen := s.chainCache.Generation()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	chainBatch, err := s.chain.VerifyTxBatch(ctx, request.TxHash, request.Root)
	if err != nil {
		fail(c, http.StatusBadGateway, 50201, "无法从链上验证批次交易: "+err.Error())
		return
	}
	if int(chainBatch.Count) != request.Manifest.Count {
		fail(c, http.StatusBadRequest, 40001, "链上批次数量与清单不一致")
		return
	}
	if !strings.EqualFold(rebuiltRoot.Hex(), chainBatch.Root) {
		fail(c, http.StatusBadRequest, 40001, "清单重建的 Merkle Root 与链上不一致")
		return
	}
	if err := validateManifestEntries(ctx, s.chain, request.Manifest.Entries); err != nil {
		fail(c, http.StatusBadRequest, 40001, err.Error())
		return
	}

	// 以服务端重建的 leaf/proof 为准，避免客户端保存伪造证明
	for i := range request.Manifest.Entries {
		proof := merkle.Proof(layers, i)
		proofHex := make([]string, len(proof))
		for j, node := range proof {
			proofHex[j] = node.Hex()
		}
		request.Manifest.Entries[i].Leaf = layers[0][i].Hex()
		request.Manifest.Entries[i].Proof = proofHex
	}
	request.Manifest.Root = rebuiltRoot.Hex()
	request.Manifest.Count = len(entries)
	request.Manifest.BatchID = chainBatch.ID
	if request.Manifest.CreatedAt.IsZero() {
		request.Manifest.CreatedAt = time.Now()
	}
	encoded, err := json.Marshal(request.Manifest)
	if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "序列化清单失败")
		return
	}

	blockTime := chainBatch.BlockTime
	if blockTime.IsZero() {
		blockTime = time.Unix(int64(chainBatch.Timestamp), 0)
	}

	var batch model.Batch
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		err := tx.Where("chain_batch_id = ?", chainBatch.ID).First(&batch).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("查询批次失败: %w", err)
		}

		batch.ChainBatchID = chainBatch.ID
		batch.Root = chainBatch.Root
		batch.Count = int(chainBatch.Count)
		batch.BlockNumber = chainBatch.BlockNumber
		batch.BlockTime = blockTime
		batch.TxHash = request.TxHash
		batch.Anchor = chainBatch.Anchor
		if batch.ID == 0 {
			if err := tx.Create(&batch).Error; err != nil {
				return fmt.Errorf("保存批次失败: %w", err)
			}
		} else if err := tx.Save(&batch).Error; err != nil {
			return fmt.Errorf("更新批次失败: %w", err)
		}

		var manifestRecord model.BatchManifest
		err = tx.Where("batch_id = ?", batch.ID).First(&manifestRecord).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("查询清单失败: %w", err)
		}
		manifestRecord.BatchID = batch.ID
		manifestRecord.ManifestJSON = string(encoded)
		if manifestRecord.ID == 0 {
			if err := tx.Create(&manifestRecord).Error; err != nil {
				return fmt.Errorf("保存清单失败: %w", err)
			}
		} else if err := tx.Save(&manifestRecord).Error; err != nil {
			return fmt.Errorf("更新清单失败: %w", err)
		}
		if err := saveManifestEntriesTx(tx, batch.ID, request.Manifest); err != nil {
			return fmt.Errorf("保存清单条目索引失败: %w", err)
		}
		return nil
	}); err != nil {
		fail(c, http.StatusInternalServerError, 50001, err.Error())
		return
	}

	// 仅当批次区块已被 Indexer 检查点覆盖且达确认深度时才写入缓存，避免浅层/检查点后回滚造成误判。
	if batch.BlockNumber > 0 && s.isChainBlockConfirmed(c.Request.Context(), batch.BlockNumber) {
		s.chainCache.RememberConfirmedBatchRoot(cacheGen, batch.ChainBatchID, batch.Root)
	}

	s.audit(c, "batch.confirm", "batch", uintToString(batch.ID), gin.H{
		"chainBatchId": batch.ChainBatchID,
		"root":         batch.Root,
		"count":        batch.Count,
	})

	respondOK(c, gin.H{
		"batch":    batch,
		"manifest": request.Manifest,
	})
}

// submissionReader 只暴露批次校验需要的最小链上读取能力，便于单元测试。
type submissionReader interface {
	SubmissionByID(context.Context, uint64) (*chain.Submission, error)
}

// validateManifestEntries 确认清单中的每条留证记录都真实存在于链上，且字段与链上记录一致。
// 使用有界并发查询降低大批量确认延迟；任一条目失败即取消在途查询。
func validateManifestEntries(ctx context.Context, reader submissionReader, items []merkle.ManifestEntry) error {
	seen := make(map[uint64]struct{}, len(items))
	for _, item := range items {
		if _, exists := seen[item.SubmissionID]; exists {
			return fmt.Errorf("清单中存在重复的 submissionId: %d", item.SubmissionID)
		}
		seen[item.SubmissionID] = struct{}{}
	}

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(12)
	for _, item := range items {
		entry := item
		g.Go(func() error {
			onChain, err := reader.SubmissionByID(gctx, entry.SubmissionID)
			if err != nil {
				return fmt.Errorf("读取链上留证记录 #%d 失败: %w", entry.SubmissionID, err)
			}
			if onChain == nil {
				return fmt.Errorf("清单条目 #%d 不是链上真实留证记录", entry.SubmissionID)
			}
			if onChain.AssignmentID != entry.AssignmentID {
				return fmt.Errorf("清单条目 #%d 的成果任务编号与链上不一致", entry.SubmissionID)
			}
			if !strings.EqualFold(onChain.FileHash, entry.FileHash) {
				return fmt.Errorf("清单条目 #%d 的文件哈希与链上不一致", entry.SubmissionID)
			}
			if !strings.EqualFold(onChain.Submitter, entry.Submitter) {
				return fmt.Errorf("清单条目 #%d 的留证者与链上不一致", entry.SubmissionID)
			}
			if onChain.Timestamp != entry.Timestamp {
				return fmt.Errorf("清单条目 #%d 的时间戳与链上不一致", entry.SubmissionID)
			}
			if entry.FileName != "" && onChain.FileName != entry.FileName {
				return fmt.Errorf("清单条目 #%d 的文件名与链上不一致", entry.SubmissionID)
			}
			return nil
		})
	}
	return g.Wait()
}

func (s *Server) listBatches(c *gin.Context) {
	var batches []model.Batch
	if err := s.readDB.Order("chain_batch_id DESC").Find(&batches).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询批次失败")
		return
	}

	hasManifestSet := make(map[uint]struct{}, len(batches))
	if len(batches) > 0 {
		var manifestBatchIDs []uint
		if err := s.readDB.Model(&model.BatchManifest{}).
			Distinct("batch_id").
			Pluck("batch_id", &manifestBatchIDs).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "查询批次清单状态失败")
			return
		}
		for _, bid := range manifestBatchIDs {
			hasManifestSet[bid] = struct{}{}
		}
	}

	items := make([]gin.H, 0, len(batches))
	for _, batch := range batches {
		_, hasManifest := hasManifestSet[batch.ID]
		items = append(items, gin.H{
			"batch":       batch,
			"hasManifest": hasManifest,
		})
	}

	respondOK(c, gin.H{"items": items})
}

func (s *Server) getBatchManifest(c *gin.Context) {
	batch, ok := s.findBatch(c)
	if !ok {
		fail(c, http.StatusNotFound, 40401, "批次不存在")
		return
	}

	var record model.BatchManifest
	if err := s.readDB.Where("batch_id = ?", batch.ID).First(&record).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "该批次没有保存清单")
		return
	}

	c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(record.ManifestJSON))
}

func (s *Server) verifyBatch(c *gin.Context) {
	batch, ok := s.findBatch(c)
	if !ok {
		fail(c, http.StatusNotFound, 40401, "批次不存在")
		return
	}

	var request verifyBatchRequest
	if !bindJSON(c, &request) {
		return
	}

	leaf := request.Leaf
	proof := request.Proof
	submissionID := uint64(0)

	if request.SubmissionID != nil {
		targetSubID := uint64(*request.SubmissionID)
		var entryRow model.BatchManifestEntry
		indexErr := s.readDB.Where("batch_id = ? AND submission_id = ?", batch.ID, targetSubID).First(&entryRow).Error
		proofCorrupted := false
		if indexErr == nil {
			var parsedProof []string
			if err := json.Unmarshal([]byte(entryRow.ProofJSON), &parsedProof); err == nil {
				leaf = entryRow.Leaf
				proof = parsedProof
				submissionID = entryRow.SubmissionID
			} else {
				proofCorrupted = true
			}
		} else if !errors.Is(indexErr, gorm.ErrRecordNotFound) {
			fail(c, http.StatusInternalServerError, 50001, "查询批次清单索引失败")
			return
		}
		if indexErr != nil || proofCorrupted {
			if errors.Is(indexErr, gorm.ErrRecordNotFound) && !proofCorrupted && s.manifestEntriesBackfilled.Load() {
				var manifestCount int64
				if cntErr := s.readDB.Model(&model.BatchManifest{}).Where("batch_id = ?", batch.ID).Count(&manifestCount).Error; cntErr != nil {
					fail(c, http.StatusInternalServerError, 50001, "查询批次清单失败")
					return
				}
				if manifestCount == 0 {
					fail(c, http.StatusNotFound, 40401, "该批次没有保存清单，无法按留证记录 ID 验证")
					return
				}
				fail(c, http.StatusNotFound, 40401, "该留证记录不在当前批次中")
				return
			}
			manifest, err := s.loadManifest(batch.ID)
			if err != nil {
				fail(c, http.StatusNotFound, 40401, "该批次没有保存清单，无法按留证记录 ID 验证")
				return
			}
			found := false
			for _, entry := range manifest.Entries {
				if entry.SubmissionID == targetSubID {
					leaf = entry.Leaf
					proof = entry.Proof
					submissionID = entry.SubmissionID
					found = true
					break
				}
			}
			if !found {
				fail(c, http.StatusNotFound, 40401, "该留证记录不在当前批次中")
				return
			}
		}
	}

	if !hashPattern.MatchString(strings.ToLower(leaf)) {
		fail(c, http.StatusBadRequest, 40001, "叶子哈希格式不正确")
		return
	}

	valid := false
	proofLenValid := batch.Count <= 0 || len(proof) == expectedMerkleProofLen(batch.Count)
	if !proofLenValid {
		valid = false
	} else if s.chain != nil &&
		!(s.chainCache.IsConfirmedBatchRoot(batch.ChainBatchID, batch.Root) &&
			s.chainCache.EnsureChainAnchorFresh(c.Request.Context(), s.chain)) {
		cacheGen := s.chainCache.Generation()
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		result, err := s.chain.VerifyBatchProof(ctx, batch.ChainBatchID, leaf, proof)
		if err != nil {
			fail(c, http.StatusBadGateway, 50201, "链上验证失败: "+err.Error())
			return
		}
		valid = result
		// 仅当链上验真通过、本地 batch.Root 也能折叠出同一证明，且批次区块已被检查点覆盖并达确认深度时才缓存。
		if valid && batch.BlockNumber > 0 && s.isChainBlockConfirmed(c.Request.Context(), batch.BlockNumber) {
			proofHashes := make([]common.Hash, len(proof))
			for i, item := range proof {
				proofHashes[i] = common.HexToHash(item)
			}
			if merkle.Verify(common.HexToHash(batch.Root), common.HexToHash(leaf), proofHashes) {
				s.chainCache.RememberConfirmedBatchRoot(cacheGen, batch.ChainBatchID, batch.Root)
			}
		}
	} else {
		proofHashes := make([]common.Hash, len(proof))
		for i, item := range proof {
			proofHashes[i] = common.HexToHash(item)
		}
		valid = merkle.Verify(common.HexToHash(batch.Root), common.HexToHash(leaf), proofHashes)
	}

	respondOK(c, gin.H{
		"valid":        valid,
		"batchId":      batch.ChainBatchID,
		"localBatchId": batch.ID,
		"submissionId": submissionID,
		"leaf":         leaf,
		"proof":        proof,
	})
}

// findBatch 默认按本地主键查找；显式传 ?by=chain 时按链上批次编号查找。
// 不再混用两个编号，避免本地 PK 与 chain_batch_id 相同时取错批次。
func (s *Server) findBatch(c *gin.Context) (model.Batch, bool) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		return model.Batch{}, false
	}

	var batch model.Batch
	var err error
	if strings.EqualFold(c.Query("by"), "chain") {
		err = s.readDB.Where("chain_batch_id = ?", id).First(&batch).Error
	} else {
		err = s.readDB.First(&batch, id).Error
	}
	if err != nil {
		return model.Batch{}, false
	}
	return batch, true
}

// saveManifestEntries 把清单展开写入 batch_manifest_entries，供 proof/receipt 直接按 submission_id 查询。
func (s *Server) saveManifestEntries(batchID uint, manifest merkle.Manifest) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		return saveManifestEntriesTx(tx, batchID, manifest)
	})
}

func saveManifestEntriesTx(tx *gorm.DB, batchID uint, manifest merkle.Manifest) error {
	if err := tx.Where("batch_id = ?", batchID).Delete(&model.BatchManifestEntry{}).Error; err != nil {
		return err
	}
	rows := make([]model.BatchManifestEntry, 0, len(manifest.Entries))
	for _, entry := range manifest.Entries {
		proofJSON, err := json.Marshal(entry.Proof)
		if err != nil {
			return err
		}
		rows = append(rows, model.BatchManifestEntry{
			BatchID:      batchID,
			SubmissionID: entry.SubmissionID,
			AssignmentID: entry.AssignmentID,
			FileName:     entry.FileName,
			FileHash:     entry.FileHash,
			Submitter:    entry.Submitter,
			Timestamp:    entry.Timestamp,
			Leaf:         entry.Leaf,
			ProofJSON:    string(proofJSON),
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.CreateInBatches(rows, 200).Error
}

func (s *Server) loadManifest(batchID uint) (*merkle.Manifest, error) {
	var record model.BatchManifest
	if err := s.readDB.Where("batch_id = ?", batchID).First(&record).Error; err != nil {
		return nil, err
	}
	var manifest merkle.Manifest
	if err := json.Unmarshal([]byte(record.ManifestJSON), &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}
