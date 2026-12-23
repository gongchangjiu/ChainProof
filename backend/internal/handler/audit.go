package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"chainproof/backend/internal/merkle"
	"chainproof/backend/internal/model"
)

const (
	auditQueueCapacity = 1024
	auditBatchSize     = 50
	auditFlushInterval = 200 * time.Millisecond

	manifestEntriesBackfilledKey = "manifest_entries.backfilled"
)

func (s *Server) startAuditWorker() {
	s.auditCh = make(chan model.AuditLog, auditQueueCapacity)
	s.auditFlushCh = make(chan chan struct{}, 16)
	s.auditDone = make(chan struct{})

	go s.runAuditWorker()
}

func (s *Server) runAuditWorker() {
	defer close(s.auditDone)

	buf := make([]model.AuditLog, 0, auditBatchSize)
	ticker := time.NewTicker(auditFlushInterval)
	defer ticker.Stop()

	flush := func() {
		if len(buf) == 0 {
			return
		}
		batch := make([]model.AuditLog, len(buf))
		copy(batch, buf)
		buf = buf[:0]
		if err := s.db.Transaction(func(tx *gorm.DB) error {
			return tx.CreateInBatches(batch, 200).Error
		}); err != nil {
			log.Printf("async audit batch insert failed (count=%d), falling back to row-by-row insert: %v", len(batch), err)
			for idx := range batch {
				row := batch[idx]
				row.ID = 0
				if rowErr := s.db.Create(&row).Error; rowErr != nil {
					log.Printf("async audit row fallback failed (action=%s): %v", row.Action, rowErr)
				}
			}
		}
	}

	drainQueue := func() {
		for {
			select {
			case entry, ok := <-s.auditCh:
				if !ok {
					flush()
					return
				}
				buf = append(buf, entry)
				if len(buf) >= auditBatchSize {
					flush()
				}
			default:
				flush()
				return
			}
		}
	}

	for {
		select {
		case entry, ok := <-s.auditCh:
			if !ok {
				flush()
				return
			}
			buf = append(buf, entry)
			if len(buf) >= auditBatchSize {
				flush()
			}
		case done := <-s.auditFlushCh:
			drainQueue()
			close(done)
		case <-ticker.C:
			flush()
		}
	}
}

// FlushAudit 等待此调用前已入队的所有审计日志完成落盘。
func (s *Server) FlushAudit(ctx context.Context) {
	if s == nil {
		return
	}
	s.auditMu.RLock()
	if s.auditClosed || s.auditFlushCh == nil {
		s.auditMu.RUnlock()
		return
	}
	done := make(chan struct{})
	select {
	case s.auditFlushCh <- done:
		s.auditMu.RUnlock()
	case <-ctx.Done():
		s.auditMu.RUnlock()
		return
	}

	select {
	case <-done:
	case <-s.auditDone:
	case <-ctx.Done():
	}
}

func (s *Server) closeAuditWorker() {
	s.auditMu.Lock()
	if s.auditClosed || s.auditCh == nil {
		s.auditClosed = true
		s.auditMu.Unlock()
		return
	}
	s.auditClosed = true
	close(s.auditCh)
	s.auditMu.Unlock()

	<-s.auditDone
}

// audit 在请求协程内同步提取所有上下文数据后异步批量落盘；
// 若队列已满或服务正在关闭，则同步回压直写数据库，确保零静默丢失。
func (s *Server) audit(c *gin.Context, action, targetType, targetID string, detail interface{}) {
	actorID := uint(0)
	if user, ok := currentUser(c); ok {
		actorID = user.ID
	}

	detailJSON := ""
	if detail != nil {
		if encoded, err := jsonMarshal(detail); err == nil {
			detailJSON = encoded
		}
	}

	entry := model.AuditLog{
		ActorID:    actorID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		DetailJSON: detailJSON,
		IP:         c.ClientIP(),
		CreatedAt:  time.Now(),
	}

	s.auditMu.RLock()
	if !s.auditClosed && s.auditCh != nil {
		select {
		case s.auditCh <- entry:
			s.auditMu.RUnlock()
			return
		default:
			s.auditMu.RUnlock()
			log.Printf("warning: audit queue full (cap=%d), falling back to synchronous write for action=%s", auditQueueCapacity, action)
			if err := s.db.Create(&entry).Error; err != nil {
				log.Printf("synchronous audit fallback failed: %v", err)
			}
			return
		}
	}
	s.auditMu.RUnlock()

	if err := s.db.Create(&entry).Error; err != nil {
		log.Printf("synchronous audit write failed: %v", err)
	}
}

// backfillManifestEntries 启动时执行一次性幂等回填：
// 将尚未展开到 batch_manifest_entries 的旧 batch_manifests 校验后写入索引表，完成后在 sync_state 落盘标记。
func (s *Server) backfillManifestEntries() {
	var state model.SyncState
	err := s.db.Where("key = ?", manifestEntriesBackfilledKey).First(&state).Error
	if err == nil && state.Value == "1" {
		s.manifestEntriesBackfilled.Store(true)
		return
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("check manifest backfill state failed: %v", err)
		return
	}

	var manifests []model.BatchManifest
	if err := s.db.Where("batch_id NOT IN (SELECT DISTINCT batch_id FROM batch_manifest_entries)").
		Order("id ASC").
		Find(&manifests).Error; err != nil {
		log.Printf("query unindexed batch_manifests failed: %v", err)
		return
	}

	hadSkipped := false
	for _, record := range manifests {
		var batch model.Batch
		if err := s.db.First(&batch, record.BatchID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			log.Printf("manifest backfill load batch %d failed: %v", record.BatchID, err)
			return
		}
		if batch.ChainBatchID == 0 || batch.Root == "" {
			hadSkipped = true
			continue
		}

		var manifest merkle.Manifest
		if err := json.Unmarshal([]byte(record.ManifestJSON), &manifest); err != nil {
			hadSkipped = true
			continue
		}

		rootHash := common.HexToHash(batch.Root)
		rows := make([]model.BatchManifestEntry, 0, len(manifest.Entries))
		for _, entry := range manifest.Entries {
			proofHashes := make([]common.Hash, len(entry.Proof))
			for i, node := range entry.Proof {
				proofHashes[i] = common.HexToHash(node)
			}
			if !merkle.Verify(rootHash, common.HexToHash(entry.Leaf), proofHashes) {
				hadSkipped = true
				continue
			}
			proofJSON, err := json.Marshal(entry.Proof)
			if err != nil {
				hadSkipped = true
				continue
			}
			rows = append(rows, model.BatchManifestEntry{
				BatchID:      batch.ID,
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

		if len(rows) > 0 {
			if err := s.db.Transaction(func(tx *gorm.DB) error {
				return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 200).Error
			}); err != nil {
				log.Printf("manifest backfill insert batch %d failed: %v", batch.ID, err)
				return
			}
		}
	}

	// 若历史清单存在未通过校验或损坏条目，不标记全库已完整回填，保留 verifyBatch 回退读取原清单返回 valid:false 的能力。
	if hadSkipped {
		return
	}

	now := time.Now()
	if err := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&model.SyncState{
		Key:       manifestEntriesBackfilledKey,
		Value:     "1",
		UpdatedAt: now,
	}).Error; err != nil {
		log.Printf("save manifest backfill state failed: %v", err)
		return
	}
	s.manifestEntriesBackfilled.Store(true)
}
