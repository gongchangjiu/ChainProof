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

	query := s.db.Model(&model.Submission{})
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

	entries := make([]merkle.Entry, 0, len(submissions))
	for _, submission := range submissions {
		chainAssignmentID := submission.ChainAssignmentID
		if chainAssignmentID == 0 && submission.AssignmentID != 0 {
			var assignment model.Assignment
			if err := s.db.First(&assignment, submission.AssignmentID).Error; err == nil {
				chainAssignmentID = assignment.ChainAssignmentID
			}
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
			Leaf:         merkle.Leaf(entries[i]).Hex(),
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
	if !bindJSON(c, &request) {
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
	if len(request.Manifest.Entries) != request.Manifest.Count {
		fail(c, http.StatusBadRequest, 40001, "清单数量与条目数不一致")
		return
	}
	if err := validateManifestEntries(ctx, s.chain, request.Manifest.Entries); err != nil {
		fail(c, http.StatusBadRequest, 40001, err.Error())
		return
	}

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
	if !strings.EqualFold(rebuiltRoot.Hex(), chainBatch.Root) ||
		!strings.EqualFold(rebuiltRoot.Hex(), request.Root) {
		fail(c, http.StatusBadRequest, 40001, "清单重建的 Merkle Root 与链上不一致")
		return
	}

	// 以服务端重建的 leaf/proof 为准，避免客户端保存伪造证明
	for i := range request.Manifest.Entries {
		proof := merkle.Proof(layers, i)
		proofHex := make([]string, len(proof))
		for j, node := range proof {
			proofHex[j] = node.Hex()
		}
		request.Manifest.Entries[i].Leaf = merkle.Leaf(entries[i]).Hex()
		request.Manifest.Entries[i].Proof = proofHex
	}
	request.Manifest.Root = rebuiltRoot.Hex()
	request.Manifest.Count = len(entries)

	var batch model.Batch
	err = s.db.Where("chain_batch_id = ?", chainBatch.ID).First(&batch).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, http.StatusInternalServerError, 50001, "查询批次失败")
		return
	}

	blockTime := chainBatch.BlockTime
	if blockTime.IsZero() {
		blockTime = time.Unix(int64(chainBatch.Timestamp), 0)
	}

	batch.ChainBatchID = chainBatch.ID
	batch.Root = chainBatch.Root
	batch.Count = int(chainBatch.Count)
	batch.BlockNumber = chainBatch.BlockNumber
	batch.BlockTime = blockTime
	batch.TxHash = request.TxHash
	batch.Anchor = chainBatch.Anchor
	if batch.ID == 0 {
		if err := s.db.Create(&batch).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "保存批次失败")
			return
		}
	} else if err := s.db.Save(&batch).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新批次失败")
		return
	}

	request.Manifest.BatchID = chainBatch.ID
	if request.Manifest.CreatedAt.IsZero() {
		request.Manifest.CreatedAt = time.Now()
	}
	encoded, err := json.Marshal(request.Manifest)
	if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "序列化清单失败")
		return
	}

	var manifestRecord model.BatchManifest
	err = s.db.Where("batch_id = ?", batch.ID).First(&manifestRecord).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, http.StatusInternalServerError, 50001, "查询清单失败")
		return
	}
	manifestRecord.BatchID = batch.ID
	manifestRecord.ManifestJSON = string(encoded)
	if manifestRecord.ID == 0 {
		if err := s.db.Create(&manifestRecord).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "保存清单失败")
			return
		}
	} else if err := s.db.Save(&manifestRecord).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "更新清单失败")
		return
	}
	if err := s.saveManifestEntries(batch.ID, request.Manifest); err != nil {
		fail(c, http.StatusInternalServerError, 50001, "保存清单条目索引失败")
		return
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
// 仅校验 Merkle root 无法阻止项目负责人为不存在的留证记录伪造“可验证”证明。
func validateManifestEntries(ctx context.Context, reader submissionReader, items []merkle.ManifestEntry) error {
	seen := make(map[uint64]struct{}, len(items))
	for _, item := range items {
		if _, exists := seen[item.SubmissionID]; exists {
			return fmt.Errorf("清单中存在重复的 submissionId: %d", item.SubmissionID)
		}
		seen[item.SubmissionID] = struct{}{}

		onChain, err := reader.SubmissionByID(ctx, item.SubmissionID)
		if err != nil {
			return fmt.Errorf("读取链上留证记录 #%d 失败: %w", item.SubmissionID, err)
		}
		if onChain == nil {
			return fmt.Errorf("清单条目 #%d 不是链上真实留证记录", item.SubmissionID)
		}
		if onChain.AssignmentID != item.AssignmentID {
			return fmt.Errorf("清单条目 #%d 的成果任务编号与链上不一致", item.SubmissionID)
		}
		if !strings.EqualFold(onChain.FileHash, item.FileHash) {
			return fmt.Errorf("清单条目 #%d 的文件哈希与链上不一致", item.SubmissionID)
		}
		if !strings.EqualFold(onChain.Submitter, item.Submitter) {
			return fmt.Errorf("清单条目 #%d 的留证者与链上不一致", item.SubmissionID)
		}
		if onChain.Timestamp != item.Timestamp {
			return fmt.Errorf("清单条目 #%d 的时间戳与链上不一致", item.SubmissionID)
		}
		if item.FileName != "" && onChain.FileName != item.FileName {
			return fmt.Errorf("清单条目 #%d 的文件名与链上不一致", item.SubmissionID)
		}
	}
	return nil
}

func (s *Server) listBatches(c *gin.Context) {
	var batches []model.Batch
	if err := s.db.Order("chain_batch_id DESC").Find(&batches).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询批次失败")
		return
	}

	items := make([]gin.H, 0, len(batches))
	for _, batch := range batches {
		var count int64
		_ = s.db.Model(&model.BatchManifest{}).Where("batch_id = ?", batch.ID).Count(&count).Error
		items = append(items, gin.H{
			"batch":       batch,
			"hasManifest": count > 0,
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
	if err := s.db.Where("batch_id = ?", batch.ID).First(&record).Error; err != nil {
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
		manifest, err := s.loadManifest(batch.ID)
		if err != nil {
			fail(c, http.StatusNotFound, 40401, "该批次没有保存清单，无法按留证记录 ID 验证")
			return
		}
		found := false
		for _, entry := range manifest.Entries {
			if entry.SubmissionID == uint64(*request.SubmissionID) {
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

	if !hashPattern.MatchString(strings.ToLower(leaf)) {
		fail(c, http.StatusBadRequest, 40001, "叶子哈希格式不正确")
		return
	}

	valid := false
	if s.chain != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		result, err := s.chain.VerifyBatchProof(ctx, batch.ChainBatchID, leaf, proof)
		if err != nil {
			fail(c, http.StatusBadGateway, 50201, "链上验证失败: "+err.Error())
			return
		}
		valid = result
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
		err = s.db.Where("chain_batch_id = ?", id).First(&batch).Error
	} else {
		err = s.db.First(&batch, id).Error
	}
	if err != nil {
		return model.Batch{}, false
	}
	return batch, true
}

// saveManifestEntries 把清单展开写入 batch_manifest_entries，供 proof/receipt 直接按 submission_id 查询。
func (s *Server) saveManifestEntries(batchID uint, manifest merkle.Manifest) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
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
	})
}

func (s *Server) loadManifest(batchID uint) (*merkle.Manifest, error) {
	var record model.BatchManifest
	if err := s.db.Where("batch_id = ?", batchID).First(&record).Error; err != nil {
		return nil, err
	}
	var manifest merkle.Manifest
	if err := json.Unmarshal([]byte(record.ManifestJSON), &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}
