package chain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"chainproof/backend/internal/model"
)

const (
	checkpointKey               = "indexer.checkpoint"
	lastBlockKey                = "indexer.last_block"
	lastBlockHashKey            = "indexer.last_block_hash"
	assignmentBackfill          = "indexer.assignment_backfilled"
	assignmentStatusBackfill    = "indexer.assignment_status_backfilled"
	studentAuthBackfill         = "indexer.student_auth_backfilled"
	assignmentMetadataBackupKey = "indexer.assignment_metadata_backup"

	defaultIndexerChunkSize uint64 = 2000
	indexerStepTimeout             = 15 * time.Second
)

type indexerCheckpoint struct {
	Block uint64 `json:"block"`
	Hash  string `json:"hash"`
}

type assignmentMetadataItem struct {
	ChainAssignmentID uint64 `json:"chainAssignmentId"`
	Title             string `json:"title"`
	Course            string `json:"course"`
	Description       string `json:"description"`
	CourseID          uint   `json:"courseId"`
	MetadataURI       string `json:"metadataUri"`
}

// Indexer 轮询链上事件并写入链下索引；链上仍是事实来源，索引可重建。
type Indexer struct {
	reader            Reader
	db                *gorm.DB
	interval          time.Duration
	startBlock        atomic.Uint64
	chunkSize         uint64
	onReset           func()
	onCheckpoint      func(uint64)
	onCheckpointState func(uint64, string)

	cpMu             sync.RWMutex
	cachedCheckpoint bool
	cachedBlock      uint64
	cachedHash       string
	cachedBackfilled bool
}

func NewIndexer(reader Reader, db *gorm.DB, interval time.Duration) *Indexer {
	return &Indexer{
		reader:    reader,
		db:        db,
		interval:  interval,
		chunkSize: defaultIndexerChunkSize,
	}
}

// SetStartBlock 配置合约部署区块号作为首次扫链起点，避免公网测试网从块 0 全量扫描。
func (i *Indexer) SetStartBlock(block uint64) {
	if i != nil {
		i.startBlock.Store(block)
	}
}

// SetChunkSize 配置单次 eth_getLogs 的区块窗口大小。
func (i *Indexer) SetChunkSize(size uint64) {
	if i != nil && size > 0 {
		i.chunkSize = size
	}
}

// SetOnReset 注册链重置/分叉重建完成后的回调，用于失效上层只读缓存。
func (i *Indexer) SetOnReset(fn func()) {
	if i != nil {
		i.onReset = fn
	}
}

// SetOnCheckpoint 注册检查点推进后的回调，用于同步上层缓存已确认检查点高度。
func (i *Indexer) SetOnCheckpoint(fn func(uint64)) {
	if i != nil {
		i.onCheckpoint = fn
	}
}

// SetOnCheckpointState 注册检查点推进后的回调（含块号与规范哈希），供上层读缓存做轻量链身份自检。
func (i *Indexer) SetOnCheckpointState(fn func(uint64, string)) {
	if i != nil {
		i.onCheckpointState = fn
	}
}

func (i *Indexer) notifyCheckpoint(block uint64, hash string) {
	if i.onCheckpoint != nil {
		i.onCheckpoint(block)
	}
	if i.onCheckpointState != nil {
		i.onCheckpointState(block, hash)
	}
}

func (i *Indexer) effectiveChunkSize() uint64 {
	if i.chunkSize == 0 {
		return defaultIndexerChunkSize
	}
	return i.chunkSize
}

func (i *Indexer) Run(ctx context.Context) {
	if i == nil || i.reader == nil {
		return
	}
	if i.interval <= 0 {
		i.interval = 3 * time.Second
	}

	i.syncOnce(ctx)

	ticker := time.NewTicker(i.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			i.syncOnce(ctx)
		}
	}
}

func (i *Indexer) syncOnce(parent context.Context) {
	if err := i.sync(parent); err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("indexer sync failed: %v", err)
	}
}

func (i *Indexer) sync(parent context.Context) error {
	batchReader, hasBatchReader := i.reader.(BatchEventReader)

	stepCtx, stepCancel := context.WithTimeout(parent, indexerStepTimeout)
	var latest uint64
	var latestHash string
	var err error
	if hasBatchReader {
		latest, latestHash, err = batchReader.LatestHeader(stepCtx)
	} else {
		latest, err = i.reader.LatestBlock(stepCtx)
	}
	stepCancel()
	if err != nil {
		return err
	}

	last, storedHash := i.checkpoint()
	if last > 0 {
		if last > latest {
			log.Printf(
				"chain reset detected: stored block %d is ahead of latest block %d, rebuilding chain index",
				last,
				latest,
			)
			if err := i.resetIndex(); err != nil {
				return err
			}
			last = 0
			storedHash = ""
		} else if latest == last && storedHash != "" && latestHash != "" {
			// 空转路径：直接复用单次 LatestHeader 的高度与哈希比对，零额外 RPC。
			if !strings.EqualFold(latestHash, storedHash) {
				log.Printf("chain reset detected at block %d, rebuilding chain index", last)
				if err := i.resetIndex(); err != nil {
					return err
				}
				last = 0
				storedHash = ""
			} else if i.allBackfillsDone() {
				i.notifyCheckpoint(last, storedHash)
				return nil
			}
		} else {
			hashCtx, hashCancel := context.WithTimeout(parent, indexerStepTimeout)
			currentHash, hashErr := i.reader.BlockHash(hashCtx, last)
			hashCancel()
			if hashErr != nil {
				return hashErr
			}
			if storedHash == "" {
				// 旧库只有 last_block、没有区块哈希：不删除已有索引，补写检查点后继续。
				if err := i.setCheckpoint(last, currentHash); err != nil {
					return err
				}
				storedHash = currentHash
				log.Printf("initialized indexer checkpoint at block %d without reset", last)
			} else if !strings.EqualFold(currentHash, storedHash) {
				log.Printf("chain reset detected at block %d, rebuilding chain index", last)
				if err := i.resetIndex(); err != nil {
					return err
				}
				last = 0
				storedHash = ""
			}
		}
	}

	// 旧库 3 处历史补扫均按区块分片执行，每片独立超时 + 单事务入库。
	if last > 0 && !i.allBackfillsDone() {
		if err := i.runLegacyBackfills(parent, last); err != nil {
			return err
		}
	}

	from := last + 1
	if last == 0 {
		if sb := i.startBlock.Load(); sb > 0 {
			from = sb
		}
	}
	if latest < from {
		return nil
	}

	chunkSize := i.effectiveChunkSize()
	for chunkStart := from; chunkStart <= latest; {
		if err := parent.Err(); err != nil {
			return err
		}
		chunkEnd := chunkStart + chunkSize - 1
		if chunkEnd > latest || chunkEnd < chunkStart {
			chunkEnd = latest
		}

		if err := i.syncChunk(parent, chunkStart, chunkEnd, latest, latestHash, hasBatchReader, batchReader); err != nil {
			return err
		}
		chunkStart = chunkEnd + 1
	}

	return nil
}

func (i *Indexer) runLegacyBackfills(parent context.Context, last uint64) error {
	start := i.startBlock.Load()
	if start > last {
		start = 0
	}
	chunkSize := i.effectiveChunkSize()

	if !i.hasSyncState(assignmentBackfill) {
		for s := start; s <= last; {
			e := s + chunkSize - 1
			if e > last || e < s {
				e = last
			}
			cctx, cancel := context.WithTimeout(parent, indexerStepTimeout)
			events, err := i.reader.AssignmentEvents(cctx, s, e)
			cancel()
			if err != nil {
				return err
			}
			if len(events) > 0 {
				if err := i.db.Transaction(func(tx *gorm.DB) error {
					for _, ev := range events {
						if err := i.saveAssignmentTx(tx, ev); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					return err
				}
			}
			s = e + 1
		}
		if err := i.markSyncState(assignmentBackfill); err != nil {
			return err
		}
	}

	if !i.hasSyncState(assignmentStatusBackfill) {
		for s := start; s <= last; {
			e := s + chunkSize - 1
			if e > last || e < s {
				e = last
			}
			cctx, cancel := context.WithTimeout(parent, indexerStepTimeout)
			changes, err := i.reader.AssignmentStatusEvents(cctx, s, e)
			cancel()
			if err != nil {
				return err
			}
			if len(changes) > 0 {
				if err := i.db.Transaction(func(tx *gorm.DB) error {
					for _, ch := range changes {
						if err := i.saveAssignmentStatusTx(tx, ch); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					return err
				}
			}
			s = e + 1
		}
		if err := i.markSyncState(assignmentStatusBackfill); err != nil {
			return err
		}
	}

	if !i.hasSyncState(studentAuthBackfill) {
		for s := start; s <= last; {
			e := s + chunkSize - 1
			if e > last || e < s {
				e = last
			}
			cctx, cancel := context.WithTimeout(parent, indexerStepTimeout)
			auths, err := i.reader.StudentAuthorizedEvents(cctx, s, e)
			cancel()
			if err != nil {
				return err
			}
			if len(auths) > 0 {
				if err := i.db.Transaction(func(tx *gorm.DB) error {
					for _, a := range auths {
						if err := i.saveStudentAuthorizationTx(tx, a); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					return err
				}
			}
			s = e + 1
		}
		if err := i.markSyncState(studentAuthBackfill); err != nil {
			return err
		}
	}

	i.cpMu.Lock()
	i.cachedBackfilled = true
	i.cpMu.Unlock()
	return nil
}

func (i *Indexer) syncChunk(
	parent context.Context,
	chunkStart, chunkEnd, latest uint64,
	latestHash string,
	hasBatchReader bool,
	batchReader BatchEventReader,
) error {
	chunkCtx, cancel := context.WithTimeout(parent, indexerStepTimeout)
	defer cancel()

	var (
		mergedEvents  []IndexedEvent
		assignments   []Assignment
		statusChanges []AssignmentStatusChange
		authorizations []StudentAuthorization
		submissions   []SubmittedEvent
		batches       []BatchEvent
		err           error
	)

	if hasBatchReader {
		mergedEvents, err = batchReader.FetchEvents(chunkCtx, chunkStart, chunkEnd)
		if err != nil {
			return err
		}
	} else {
		if assignments, err = i.reader.AssignmentEvents(chunkCtx, chunkStart, chunkEnd); err != nil {
			return err
		}
		if statusChanges, err = i.reader.AssignmentStatusEvents(chunkCtx, chunkStart, chunkEnd); err != nil {
			return err
		}
		if authorizations, err = i.reader.StudentAuthorizedEvents(chunkCtx, chunkStart, chunkEnd); err != nil {
			return err
		}
		if submissions, err = i.reader.SubmittedEvents(chunkCtx, chunkStart, chunkEnd); err != nil {
			return err
		}
		if batches, err = i.reader.BatchEvents(chunkCtx, chunkStart, chunkEnd); err != nil {
			return err
		}
	}

	// 核验分片尾块哈希仍在主链上再落库检查点
	chunkHash, err := i.reader.BlockHash(chunkCtx, chunkEnd)
	if err != nil {
		return err
	}
	if chunkEnd == latest && latestHash != "" && !strings.EqualFold(chunkHash, latestHash) {
		return fmt.Errorf("chain head changed while indexing chunk [%d..%d], retrying", chunkStart, chunkEnd)
	}

	// 必须在进入单连接事务前检查回填状态，避免事务内再用 i.db 申请第二条连接导致死锁。
	needBackfillMarks := !i.allBackfillsDone()

	if err := i.db.Transaction(func(tx *gorm.DB) error {
		if hasBatchReader {
			for _, ev := range mergedEvents {
				switch ev.Kind {
				case EventAssignmentCreated:
					if err := i.saveAssignmentTx(tx, ev.Assignment); err != nil {
						return err
					}
				case EventAssignmentStatusChanged:
					if err := i.saveAssignmentStatusTx(tx, ev.StatusChange); err != nil {
						return err
					}
				case EventStudentAuthorized:
					if err := i.saveStudentAuthorizationTx(tx, ev.StudentAuth); err != nil {
						return err
					}
				case EventSubmitted:
					if err := i.saveSubmissionTx(tx, ev.Submitted); err != nil {
						return err
					}
				case EventBatchAnchored:
					if err := i.saveBatchTx(tx, ev.Batch); err != nil {
						return err
					}
				}
			}
		} else {
			for _, event := range assignments {
				if err := i.saveAssignmentTx(tx, event); err != nil {
					return err
				}
			}
			for _, change := range statusChanges {
				if err := i.saveAssignmentStatusTx(tx, change); err != nil {
					return err
				}
			}
			for _, authorization := range authorizations {
				if err := i.saveStudentAuthorizationTx(tx, authorization); err != nil {
					return err
				}
			}
			for _, event := range submissions {
				if err := i.saveSubmissionTx(tx, event); err != nil {
					return err
				}
			}
			for _, event := range batches {
				if err := i.saveBatchTx(tx, event); err != nil {
					return err
				}
			}
		}

		payload, err := json.Marshal(indexerCheckpoint{Block: chunkEnd, Hash: chunkHash})
		if err != nil {
			return err
		}
		if err := upsertSyncState(tx, checkpointKey, string(payload)); err != nil {
			return err
		}
		// 首次从 0 / deploymentBlock 开始同步时补记回填标记，避免后续重复补扫。
		if needBackfillMarks {
			for _, key := range []string{assignmentBackfill, assignmentStatusBackfill, studentAuthBackfill} {
				if err := upsertSyncState(tx, key, "1"); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}

	i.cpMu.Lock()
	if chunkHash != "" {
		i.cachedCheckpoint = true
		i.cachedBlock = chunkEnd
		i.cachedHash = chunkHash
	} else {
		i.cachedCheckpoint = false
		i.cachedBlock = 0
		i.cachedHash = ""
	}
	i.cachedBackfilled = true
	i.cpMu.Unlock()
	if chunkHash != "" {
		i.notifyCheckpoint(chunkEnd, chunkHash)
	}
	return nil
}

func (i *Indexer) saveAssignment(event Assignment) error {
	return i.saveAssignmentTx(i.db, event)
}

func (i *Indexer) saveAssignmentTx(tx *gorm.DB, event Assignment) error {
	var assignment model.Assignment
	err := tx.Where("chain_assignment_id = ?", event.ID).First(&assignment).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	assignment.ChainAssignmentID = event.ID
	assignment.Title = event.Title
	assignment.Course = event.Course
	assignment.Creator = event.Creator
	if event.Deadline > 0 {
		deadline := time.Unix(int64(event.Deadline), 0)
		assignment.Deadline = &deadline
	} else {
		assignment.Deadline = nil
	}

	if assignment.ID == 0 {
		assignment.Status = "active"
		if err := tx.Create(&assignment).Error; err != nil {
			return err
		}
	} else if err := tx.Save(&assignment).Error; err != nil {
		return err
	}
	if err := i.restoreAssignmentMetadataTx(tx, &assignment, event); err != nil {
		return err
	}

	return tx.Model(&model.Submission{}).
		Where("chain_assignment_id = ? AND assignment_id = 0", event.ID).
		Update("assignment_id", assignment.ID).Error
}

func (i *Indexer) saveAssignmentStatus(event AssignmentStatusChange) error {
	return i.saveAssignmentStatusTx(i.db, event)
}

func (i *Indexer) saveAssignmentStatusTx(tx *gorm.DB, event AssignmentStatusChange) error {
	var assignment model.Assignment
	err := tx.Where("chain_assignment_id = ?", event.AssignmentID).First(&assignment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// 返回错误让同步不推进检查点，下一轮重试；否则该状态事件会永久丢失。
		return fmt.Errorf("assignment %d not indexed yet: %w", event.AssignmentID, err)
	}
	if err != nil {
		return err
	}

	status := "closed"
	if event.Active {
		status = "active"
	}
	return tx.Model(&assignment).Update("status", status).Error
}

func (i *Indexer) saveStudentAuthorization(event StudentAuthorization) error {
	return i.saveStudentAuthorizationTx(i.db, event)
}

func (i *Indexer) saveStudentAuthorizationTx(tx *gorm.DB, event StudentAuthorization) error {
	var user model.User
	err := tx.Where("wallet_address = ?", event.Student).First(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	if errors.Is(err, gorm.ErrRecordNotFound) {
		user = model.User{
			WalletAddress:   event.Student,
			Role:            "student",
			Status:          "active",
			ChainAuthorized: event.Allowed,
		}
		return tx.Create(&user).Error
	}

	updates := map[string]interface{}{"chain_authorized": event.Allowed}
	// 只有学生角色会随链上授权变化；教师/管理员的后端角色不应被链上学生角色覆盖。
	if event.Allowed && (user.Role == "" || user.Role == "student") {
		updates["role"] = "student"
	}
	return tx.Model(&user).Updates(updates).Error
}

func (i *Indexer) saveSubmission(event SubmittedEvent) error {
	return i.saveSubmissionTx(i.db, event)
}

func (i *Indexer) saveSubmissionTx(tx *gorm.DB, event SubmittedEvent) error {
	var user model.User
	userErr := tx.Where("wallet_address = ?", event.Submitter).First(&user).Error
	if errors.Is(userErr, gorm.ErrRecordNotFound) {
		user = model.User{
			WalletAddress: event.Submitter,
			Role:          "student",
			Status:        "active",
		}
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
	} else if userErr != nil {
		return userErr
	}

	var assignment model.Assignment
	assignmentID := uint(0)
	if err := tx.Where("chain_assignment_id = ?", event.AssignmentID).First(&assignment).Error; err == nil {
		assignmentID = assignment.ID
	}

	var submission model.Submission
	err := tx.Where("chain_submission_id = ?", event.ID).First(&submission).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	submission.ChainSubmissionID = event.ID
	submission.ChainAssignmentID = event.AssignmentID
	submission.AssignmentID = assignmentID
	submission.UserID = user.ID
	submission.Submitter = event.Submitter
	submission.FileHash = event.FileHash
	submission.FileName = event.FileName
	submission.URI = event.URI
	submission.BlockNumber = event.BlockNumber
	submission.BlockTime = event.BlockTime
	submission.TxHash = event.TxHash
	submission.Late = event.Late
	submission.Duplicate = event.Duplicate

	if submission.ID == 0 {
		return tx.Create(&submission).Error
	}
	return tx.Save(&submission).Error
}

func (i *Indexer) saveBatch(event BatchEvent) error {
	return i.saveBatchTx(i.db, event)
}

func (i *Indexer) saveBatchTx(tx *gorm.DB, event BatchEvent) error {
	var batch model.Batch
	err := tx.Where("chain_batch_id = ?", event.ID).First(&batch).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	batch.ChainBatchID = event.ID
	batch.Root = event.Root
	batch.Count = int(event.Count)
	batch.BlockNumber = event.BlockNumber
	batch.BlockTime = event.BlockTime
	batch.TxHash = event.TxHash
	batch.Anchor = event.Anchor

	if batch.ID == 0 {
		return tx.Create(&batch).Error
	}
	return tx.Save(&batch).Error
}

// resetIndex 在检测到本地链重启（区块哈希变化）时清空链下索引，等待重新同步。
func (i *Indexer) resetIndex() error {
	err := i.db.Transaction(func(tx *gorm.DB) error {
		if err := i.backupAssignmentMetadata(tx); err != nil {
			return err
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Submission{}).Error; err != nil {
			return err
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.BatchManifestEntry{}).Error; err != nil {
			return err
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.BatchManifest{}).Error; err != nil {
			return err
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Batch{}).Error; err != nil {
			return err
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Assignment{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).
			Where("chain_authorized = ?", true).
			Update("chain_authorized", false).Error; err != nil {
			return err
		}
		return tx.Where("key IN ?", []string{
			checkpointKey,
			lastBlockKey,
			lastBlockHashKey,
			assignmentBackfill,
			assignmentStatusBackfill,
			studentAuthBackfill,
		}).Delete(&model.SyncState{}).Error
	})
	if err != nil {
		return err
	}

	// 检测到链重置后清空旧 startBlock，确保从新链块 0 完整重建，避免早于旧部署块的事件被永久漏扫。
	i.startBlock.Store(0)

	i.cpMu.Lock()
	i.cachedCheckpoint = false
	i.cachedBlock = 0
	i.cachedHash = ""
	i.cachedBackfilled = false
	i.cpMu.Unlock()

	if i.onReset != nil {
		i.onReset()
	}
	return nil
}

// backupAssignmentMetadata 在链重置清空 assignments 前，把链下补充信息暂存到 sync_state。
func (i *Indexer) backupAssignmentMetadata(tx *gorm.DB) error {
	var assignments []model.Assignment
	if err := tx.Where("description <> '' OR course_id <> 0 OR metadata_uri <> ''").
		Find(&assignments).Error; err != nil {
		return err
	}
	if len(assignments) == 0 {
		return nil
	}

	items := make([]assignmentMetadataItem, 0, len(assignments))
	for _, assignment := range assignments {
		items = append(items, assignmentMetadataItem{
			ChainAssignmentID: assignment.ChainAssignmentID,
			Title:             assignment.Title,
			Course:            assignment.Course,
			Description:       assignment.Description,
			CourseID:          assignment.CourseID,
			MetadataURI:       assignment.MetadataURI,
		})
	}
	payload, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return upsertSyncState(tx, assignmentMetadataBackupKey, string(payload))
}

// restoreAssignmentMetadataTx 在重建索引后，按链上 ID + 标题 + 课程恢复教师补充信息，
// 避免链重启导致描述、课程关联与附件链接永久丢失。
func (i *Indexer) restoreAssignmentMetadataTx(tx *gorm.DB, assignment *model.Assignment, event Assignment) error {
	var state model.SyncState
	if err := tx.Where("key = ?", assignmentMetadataBackupKey).First(&state).Error; err != nil {
		return nil
	}
	var items []assignmentMetadataItem
	if err := json.Unmarshal([]byte(state.Value), &items); err != nil {
		return nil
	}

	match := -1
	for index, item := range items {
		if item.ChainAssignmentID == event.ID &&
			item.Title == event.Title &&
			item.Course == event.Course {
			match = index
			break
		}
	}
	if match < 0 {
		return nil
	}

	item := items[match]
	if assignment.Description == "" && assignment.CourseID == 0 && assignment.MetadataURI == "" {
		updates := map[string]interface{}{
			"description":  item.Description,
			"course_id":    item.CourseID,
			"metadata_uri": item.MetadataURI,
		}
		if err := tx.Model(assignment).Updates(updates).Error; err != nil {
			return err
		}
		assignment.Description = item.Description
		assignment.CourseID = item.CourseID
		assignment.MetadataURI = item.MetadataURI
	}

	items = append(items[:match], items[match+1:]...)
	if len(items) == 0 {
		return tx.Where("key = ?", assignmentMetadataBackupKey).Delete(&model.SyncState{}).Error
	}
	payload, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return upsertSyncState(tx, assignmentMetadataBackupKey, string(payload))
}

func (i *Indexer) allBackfillsDone() bool {
	i.cpMu.RLock()
	done := i.cachedBackfilled
	i.cpMu.RUnlock()
	if done {
		return true
	}
	if i.hasSyncState(assignmentBackfill) && i.hasSyncState(assignmentStatusBackfill) && i.hasSyncState(studentAuthBackfill) {
		i.cpMu.Lock()
		i.cachedBackfilled = true
		i.cpMu.Unlock()
		return true
	}
	return false
}

func (i *Indexer) hasSyncState(key string) bool {
	var count int64
	_ = i.db.Model(&model.SyncState{}).Where("key = ?", key).Count(&count).Error
	return count > 0
}

func (i *Indexer) markSyncState(key string) error {
	var state model.SyncState
	err := i.db.Where("key = ?", key).First(&state).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	state.Key = key
	state.Value = "1"
	state.UpdatedAt = time.Now()
	if state.ID == 0 {
		return i.db.Create(&state).Error
	}
	return i.db.Save(&state).Error
}

func (i *Indexer) checkpoint() (uint64, string) {
	i.cpMu.RLock()
	if i.cachedCheckpoint {
		b, h := i.cachedBlock, i.cachedHash
		i.cpMu.RUnlock()
		return b, h
	}
	i.cpMu.RUnlock()

	var state model.SyncState
	if err := i.db.Where("key = ?", checkpointKey).First(&state).Error; err == nil {
		var checkpoint indexerCheckpoint
		if json.Unmarshal([]byte(state.Value), &checkpoint) == nil {
			if checkpoint.Hash != "" {
				i.cpMu.Lock()
				i.cachedCheckpoint = true
				i.cachedBlock = checkpoint.Block
				i.cachedHash = checkpoint.Hash
				i.cpMu.Unlock()
			}
			return checkpoint.Block, checkpoint.Hash
		}
	}
	return i.legacyLastBlock(), i.legacyLastBlockHash()
}

func (i *Indexer) legacyLastBlock() uint64 {
	var state model.SyncState
	if err := i.db.Where("key = ?", lastBlockKey).First(&state).Error; err != nil {
		return 0
	}
	value, _ := strconv.ParseUint(state.Value, 10, 64)
	return value
}

func (i *Indexer) legacyLastBlockHash() string {
	var state model.SyncState
	if err := i.db.Where("key = ?", lastBlockHashKey).First(&state).Error; err != nil {
		return ""
	}
	return state.Value
}

func (i *Indexer) lastBlock() uint64 {
	block, _ := i.checkpoint()
	return block
}

func (i *Indexer) lastBlockHash() string {
	_, hash := i.checkpoint()
	return hash
}

// setCheckpoint 在单个事务中写入区块高度与哈希，避免只写成功一半导致误判链重置。
func (i *Indexer) setCheckpoint(block uint64, hash string) error {
	payload, err := json.Marshal(indexerCheckpoint{Block: block, Hash: hash})
	if err != nil {
		return err
	}
	if err := i.db.Transaction(func(tx *gorm.DB) error {
		return upsertSyncState(tx, checkpointKey, string(payload))
	}); err != nil {
		return err
	}
	if hash != "" {
		i.cpMu.Lock()
		i.cachedCheckpoint = true
		i.cachedBlock = block
		i.cachedHash = hash
		i.cpMu.Unlock()
		if i.onCheckpoint != nil {
			i.onCheckpoint(block)
		}
	}
	return nil
}

func upsertSyncState(tx *gorm.DB, key, value string) error {
	var state model.SyncState
	err := tx.Where("key = ?", key).First(&state).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	state.Key = key
	state.Value = value
	state.UpdatedAt = time.Now()
	if state.ID == 0 {
		return tx.Create(&state).Error
	}
	return tx.Save(&state).Error
}
