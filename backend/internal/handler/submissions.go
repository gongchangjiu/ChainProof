package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"chainproof/backend/internal/merkle"
	"chainproof/backend/internal/model"
)

func (s *Server) confirmSubmission(c *gin.Context) {
	user, ok := currentUser(c)
	if !ok {
		fail(c, http.StatusUnauthorized, 40101, "未登录")
		return
	}
	if s.chain == nil {
		fail(c, http.StatusBadGateway, 50201, "链客户端未配置，无法验证交易")
		return
	}

	var request struct {
		TxHash string `json:"txHash" binding:"required"`
		FileID uint   `json:"fileId" binding:"required"`
	}
	if !bindJSON(c, &request) {
		return
	}
	if !isTxHash(request.TxHash) {
		fail(c, http.StatusBadRequest, 40001, "交易哈希格式不正确")
		return
	}

	var asset model.FileAsset
	if err := s.db.First(&asset, request.FileID).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "文件不存在")
		return
	}
	if asset.OwnerID != user.ID {
		fail(c, http.StatusForbidden, 40301, "只能确认自己上传的文件")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	chainSubmission, err := s.chain.VerifyTxSubmitted(ctx, request.TxHash, asset.SHA256, user.WalletAddress)
	if err != nil {
		fail(c, http.StatusBadGateway, 50201, "无法从链上验证该交易: "+err.Error())
		return
	}
	if !strings.EqualFold(chainSubmission.FileHash, asset.SHA256) {
		fail(c, http.StatusBadRequest, 40001, "链上记录与上传文件哈希不一致")
		return
	}

	var assignment model.Assignment
	assignmentID := uint(0)
	assignmentErr := s.db.Where("chain_assignment_id = ?", chainSubmission.AssignmentID).First(&assignment).Error
	if assignmentErr == nil {
		assignmentID = assignment.ID
	} else if !errors.Is(assignmentErr, gorm.ErrRecordNotFound) {
		fail(c, http.StatusInternalServerError, 50001, "查询成果任务失败")
		return
	}

	blockTime := chainSubmission.BlockTime
	if blockTime.IsZero() {
		blockTime = time.Unix(int64(chainSubmission.Timestamp), 0)
	}

	var submission model.Submission
	err = s.db.Where("chain_submission_id = ?", chainSubmission.ID).First(&submission).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, http.StatusInternalServerError, 50001, "查询留证记录失败")
		return
	}

	submission.ChainSubmissionID = chainSubmission.ID
	submission.ChainAssignmentID = chainSubmission.AssignmentID
	// 索引器可能已回填本地成果任务映射；确认接口查不到时不要把它覆盖成 0。
	if assignmentID != 0 {
		submission.AssignmentID = assignmentID
	}
	submission.UserID = user.ID
	submission.Submitter = chainSubmission.Submitter
	submission.FileID = &asset.ID
	submission.FileHash = chainSubmission.FileHash
	submission.FileName = chainSubmission.FileName
	submission.URI = chainSubmission.URI
	submission.BlockNumber = chainSubmission.BlockNumber
	submission.BlockTime = blockTime
	submission.TxHash = request.TxHash
	submission.Late = chainSubmission.Late
	submission.Duplicate = chainSubmission.Duplicate

	if submission.ID == 0 {
		if err := s.db.Create(&submission).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "保存留证记录失败")
			return
		}
	} else {
		if err := s.db.Save(&submission).Error; err != nil {
			fail(c, http.StatusInternalServerError, 50001, "更新留证记录失败")
			return
		}
	}

	s.audit(c, "submission.confirm", "submission", uintToString(submission.ID), gin.H{
		"chainSubmissionId": submission.ChainSubmissionID,
		"txHash":            submission.TxHash,
	})

	respondOK(c, gin.H{
		"submission":           submission,
		"chainSubmission":      chainSubmission,
		"assignmentRegistered": assignmentID != 0,
	})
}

func (s *Server) listSubmissions(c *gin.Context) {
	user, _ := currentUser(c)
	page, pageSize := pagination(c)
	query := s.readDB.Model(&model.Submission{})

	if user.Role == "student" {
		query = query.Where("user_id = ?", user.ID)
	}
	if assignmentID := strings.TrimSpace(c.Query("assignmentId")); assignmentID != "" {
		query = query.Where("assignment_id = ?", assignmentID)
	}
	if value := strings.TrimSpace(c.Query("late")); value != "" {
		query = query.Where("late = ?", value == "true" || value == "1")
	}
	if value := strings.TrimSpace(c.Query("duplicate")); value != "" {
		query = query.Where("duplicate = ?", value == "true" || value == "1")
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("file_name LIKE ? OR file_hash LIKE ? OR tx_hash LIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询留证记录失败")
		return
	}

	var submissions []model.Submission
	if err := query.
		Order("chain_submission_id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&submissions).Error; err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询留证记录失败")
		return
	}

	respondOK(c, gin.H{
		"items":    submissions,
		"page":     page,
		"pageSize": pageSize,
		"total":    total,
	})
}

func (s *Server) getSubmission(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "留证记录 ID 不正确")
		return
	}

	var submission model.Submission
	if err := s.readDB.First(&submission, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "留证记录不存在")
		return
	}

	user, _ := currentUser(c)
	if submission.UserID != user.ID && user.Role != "teacher" && user.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "无权查看该记录")
		return
	}

	respondOK(c, submission)
}

func (s *Server) submissionProof(c *gin.Context) {
	submission, ok := s.loadPermittedSubmission(c)
	if !ok {
		return
	}

	proof, found := s.findProofForSubmission(submission.ChainSubmissionID)
	if !found {
		fail(c, http.StatusNotFound, 40401, "该记录尚未包含在任何已保存的批次清单中")
		return
	}
	respondOK(c, proof)
}

func (s *Server) submissionReceipt(c *gin.Context) {
	submission, ok := s.loadPermittedSubmission(c)
	if !ok {
		return
	}
	s.respondSubmissionReceipt(c, submission)
}

// submissionReceiptByChainID 按链上留证编号返回收据，便于前端用链上记录直接导出 JSON 证据包。
func (s *Server) submissionReceiptByChainID(c *gin.Context) {
	chainID, err := strconv.ParseUint(strings.TrimSpace(c.Param("chainId")), 10, 64)
	if err != nil || chainID == 0 {
		fail(c, http.StatusBadRequest, 40001, "链上留证记录编号不正确")
		return
	}

	user, _ := currentUser(c)
	var submission model.Submission
	err = s.readDB.Where("chain_submission_id = ?", chainID).First(&submission).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// 索引器每 3 秒轮询一次；刚留证的记录可能还没有本地索引，回读链上再返回收据。
		pending, ok := s.lookupChainSubmission(c, chainID, user)
		if !ok {
			return
		}
		submission = pending
	} else if err != nil {
		fail(c, http.StatusInternalServerError, 50001, "查询留证记录失败")
		return
	} else if submission.UserID != user.ID && user.Role != "teacher" && user.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "无权查看该记录")
		return
	}
	s.respondSubmissionReceipt(c, submission)
}

// lookupChainSubmission 在本地索引缺失时回读链上留证记录；先校验归属，避免兜底吞掉 403。
func (s *Server) lookupChainSubmission(c *gin.Context, chainID uint64, viewer model.User) (model.Submission, bool) {
	if s.chain == nil {
		fail(c, http.StatusNotFound, 40401, "留证记录不存在")
		return model.Submission{}, false
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	onChain, err := s.chain.SubmissionByID(ctx, chainID)
	if err != nil {
		fail(c, http.StatusBadGateway, 50201, "读取链上留证记录失败: "+err.Error())
		return model.Submission{}, false
	}
	if onChain == nil {
		fail(c, http.StatusNotFound, 40401, "链上不存在该留证记录")
		return model.Submission{}, false
	}
	if !strings.EqualFold(onChain.Submitter, viewer.WalletAddress) &&
		viewer.Role != "teacher" && viewer.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "无权查看该记录")
		return model.Submission{}, false
	}

	submission := model.Submission{
		ChainSubmissionID: onChain.ID,
		ChainAssignmentID: onChain.AssignmentID,
		Submitter:         onChain.Submitter,
		FileHash:          onChain.FileHash,
		FileName:          onChain.FileName,
		URI:               onChain.URI,
		BlockNumber:       onChain.BlockNumber,
		BlockTime:         onChain.BlockTime,
		Late:              onChain.Late,
		Duplicate:         onChain.Duplicate,
	}
	if submission.BlockTime.IsZero() {
		submission.BlockTime = time.Unix(int64(onChain.Timestamp), 0)
	}

	var assignment model.Assignment
	if err := s.readDB.Where("chain_assignment_id = ?", onChain.AssignmentID).First(&assignment).Error; err == nil {
		submission.AssignmentID = assignment.ID
	}
	var owner model.User
	if err := s.readDB.Where("wallet_address = ?", common.HexToAddress(onChain.Submitter).Hex()).First(&owner).Error; err == nil {
		submission.UserID = owner.ID
	} else if strings.EqualFold(onChain.Submitter, viewer.WalletAddress) {
		submission.UserID = viewer.ID
	}
	return submission, true
}

func (s *Server) respondSubmissionReceipt(c *gin.Context, submission model.Submission) {
	var assignment model.Assignment
	if submission.AssignmentID != 0 {
		_ = s.readDB.First(&assignment, submission.AssignmentID).Error
	}

	proof, hasProof := s.findProofForSubmission(submission.ChainSubmissionID)

	respondOK(c, gin.H{
		"submission": submission,
		"assignment": assignment,
		"merkle":     proof,
		"hasMerkle":  hasProof,
		"issuedAt":   time.Now().Format(time.RFC3339),
	})
}

func (s *Server) loadPermittedSubmission(c *gin.Context) (model.Submission, bool) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		fail(c, http.StatusBadRequest, 40001, "留证记录 ID 不正确")
		return model.Submission{}, false
	}

	var submission model.Submission
	if err := s.readDB.First(&submission, id).Error; err != nil {
		fail(c, http.StatusNotFound, 40401, "留证记录不存在")
		return model.Submission{}, false
	}

	user, _ := currentUser(c)
	if submission.UserID != user.ID && user.Role != "teacher" && user.Role != "admin" {
		fail(c, http.StatusForbidden, 40301, "无权查看该记录")
		return model.Submission{}, false
	}
	return submission, true
}

func (s *Server) findProofForSubmission(chainSubmissionID uint64) (gin.H, bool) {
	if result, ok := s.findProofFromIndex(chainSubmissionID); ok {
		return result, true
	}
	// 启动回填已完成时，所有历史清单均已展开至 batch_manifest_entries，未命中直接返回，避免全表反序列化。
	if s.manifestEntriesBackfilled.Load() {
		return nil, false
	}

	// 兼容升级前已保存、且回填尚未完成时的旧清单。
	var manifests []model.BatchManifest
	if err := s.readDB.Order("id DESC").Find(&manifests).Error; err != nil {
		return nil, false
	}

	for _, record := range manifests {
		var manifest merkle.Manifest
		if err := json.Unmarshal([]byte(record.ManifestJSON), &manifest); err != nil {
			continue
		}
		for _, entry := range manifest.Entries {
			if entry.SubmissionID != chainSubmissionID {
				continue
			}

			var batch model.Batch
			if err := s.readDB.First(&batch, record.BatchID).Error; err != nil {
				continue
			}
			if batch.ChainBatchID == 0 || batch.Root == "" {
				continue
			}
			proofHashes := make([]common.Hash, len(entry.Proof))
			for i, node := range entry.Proof {
				proofHashes[i] = common.HexToHash(node)
			}
			if !merkle.Verify(common.HexToHash(batch.Root), common.HexToHash(entry.Leaf), proofHashes) {
				continue
			}
			return gin.H{
				"batchId":      batch.ChainBatchID,
				"localBatchId": batch.ID,
				"root":         batch.Root,
				"entry":        entry,
			}, true
		}
	}
	return nil, false
}

func (s *Server) findProofFromIndex(chainSubmissionID uint64) (gin.H, bool) {
	// 首轮仅取最新 1 条（覆盖绝大多数直接命中场景），仅在最新批次无效时再按游标分段向历史回退，
	// 避免被反复全量锚定的历史记录一次加载全部候选行与 ProofJSON。
	var cursorBatchID uint
	hasCursor := false
	pageSize := 1

	for {
		query := s.readDB.Where("submission_id = ?", chainSubmissionID)
		if hasCursor {
			query = query.Where("batch_id < ?", cursorBatchID)
		}
		var rows []model.BatchManifestEntry
		if err := query.Order("batch_id DESC").Limit(pageSize).Find(&rows).Error; err != nil || len(rows) == 0 {
			return nil, false
		}

		for _, row := range rows {
			var batch model.Batch
			if err := s.readDB.First(&batch, row.BatchID).Error; err != nil {
				continue
			}
			if batch.ChainBatchID == 0 || batch.Root == "" {
				continue
			}

			var proof []string
			if err := json.Unmarshal([]byte(row.ProofJSON), &proof); err != nil {
				continue
			}
			proofHashes := make([]common.Hash, len(proof))
			for i, node := range proof {
				proofHashes[i] = common.HexToHash(node)
			}
			if !merkle.Verify(common.HexToHash(batch.Root), common.HexToHash(row.Leaf), proofHashes) {
				continue
			}

			entry := merkle.ManifestEntry{
				SubmissionID: row.SubmissionID,
				AssignmentID: row.AssignmentID,
				FileName:     row.FileName,
				FileHash:     row.FileHash,
				Submitter:    row.Submitter,
				Timestamp:    row.Timestamp,
				Leaf:         row.Leaf,
				Proof:        proof,
			}
			return gin.H{
				"batchId":      batch.ChainBatchID,
				"localBatchId": batch.ID,
				"root":         batch.Root,
				"entry":        entry,
			}, true
		}

		if len(rows) < pageSize {
			return nil, false
		}
		cursorBatchID = rows[len(rows)-1].BatchID
		hasCursor = true
		pageSize = 8
	}
}

func isTxHash(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) != 66 || !strings.HasPrefix(strings.ToLower(value), "0x") {
		return false
	}
	for _, r := range value[2:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}
