package chain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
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
	reader   Reader
	db       *gorm.DB
	interval time.Duration
}

func NewIndexer(reader Reader, db *gorm.DB, interval time.Duration) *Indexer {
	return &Indexer{reader: reader, db: db, interval: interval}
}

func (i *Indexer) Run(ctx context.Context) {
	if i == nil || i.reader == nil {
		return
	}
	if i.interval <= 0 {
		i.interval = 3 * time.Second
	}

	i.syncWithTimeout(ctx)

	ticker := time.NewTicker(i.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			i.syncWithTimeout(ctx)
		}
	}
}

func (i *Indexer) syncWithTimeout(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	if err := i.sync(ctx); err != nil {
		log.Printf("indexer sync failed: %v", err)
	}
}

func (i *Indexer) sync(ctx context.Context) error {
	latest, err := i.reader.LatestBlock(ctx)
	if err != nil {
		return err
	}

	last := i.lastBlock()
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
		} else {
			storedHash := i.lastBlockHash()
			if storedHash == "" {
				// 旧库只有 last_block、没有区块哈希：不删除已有索引，补写检查点后继续。
				currentHash, err := i.reader.BlockHash(ctx, last)
				if err != nil {
					return err
				}
				if err := i.setCheckpoint(last, currentHash); err != nil {
					return err
				}
				log.Printf("initialized indexer checkpoint at block %d without reset", last)
			} else {
				currentHash, err := i.reader.BlockHash(ctx, last)
				if err != nil {
					return err
				}
				if !strings.EqualFold(currentHash, storedHash) {
					log.Printf("chain reset detected at block %d, rebuilding chain index", last)
					if err := i.resetIndex(); err != nil {
						return err
					}
					last = 0
				}
			}
		}
	}

	// 旧数据库可能只有提交/批次索引；首次升级时补扫历史作业事件。
	// 不能再用 assignmentCount == 0 判断，否则 API 先建一条作业就会永久阻断补扫。
	if last > 0 && !i.hasSyncState(assignmentBackfill) {
		backfill, err := i.reader.AssignmentEvents(ctx, 0, last)
		if err != nil {
			return err
		}
		for _, event := range backfill {
			if err := i.saveAssignment(event); err != nil {
				return err
			}
		}
		if err := i.markSyncState(assignmentBackfill); err != nil {
			return err
		}
	}

	// 作业状态与链上学生授权此前未索引；旧数据库首次升级时各补扫一次。
	if last > 0 && !i.hasSyncState(assignmentStatusBackfill) {
		changes, err := i.reader.AssignmentStatusEvents(ctx, 0, last)
		if err != nil {
			return err
		}
		for _, change := range changes {
			if err := i.saveAssignmentStatus(change); err != nil {
				return err
			}
		}
		if err := i.markSyncState(assignmentStatusBackfill); err != nil {
			return err
		}
	}
	if last > 0 && !i.hasSyncState(studentAuthBackfill) {
		authorizations, err := i.reader.StudentAuthorizedEvents(ctx, 0, last)
		if err != nil {
			return err
		}
		for _, authorization := range authorizations {
			if err := i.saveStudentAuthorization(authorization); err != nil {
				return err
			}
		}
		if err := i.markSyncState(studentAuthBackfill); err != nil {
			return err
		}
	}

	from := last + 1
	if latest < from {
		return nil
	}

	assignments, err := i.reader.AssignmentEvents(ctx, from, latest)
	if err != nil {
		return err
	}
	for _, event := range assignments {
		if err := i.saveAssignment(event); err != nil {
			return err
		}
	}

	statusChanges, err := i.reader.AssignmentStatusEvents(ctx, from, latest)
	if err != nil {
		return err
	}
	for _, change := range statusChanges {
		if err := i.saveAssignmentStatus(change); err != nil {
			return err
		}
	}

	authorizations, err := i.reader.StudentAuthorizedEvents(ctx, from, latest)
	if err != nil {
		return err
	}
	for _, authorization := range authorizations {
		if err := i.saveStudentAuthorization(authorization); err != nil {
			return err
		}
	}

	submissions, err := i.reader.SubmittedEvents(ctx, from, latest)
	if err != nil {
		return err
	}
	for _, event := range submissions {
		if err := i.saveSubmission(event); err != nil {
			return err
		}
	}

	batches, err := i.reader.BatchEvents(ctx, from, latest)
	if err != nil {
		return err
	}
	for _, event := range batches {
		if err := i.saveBatch(event); err != nil {
			return err
		}
	}

	hash, err := i.reader.BlockHash(ctx, latest)
	if err != nil {
		return err
	}
	if err := i.setCheckpoint(latest, hash); err != nil {
		return err
	}
	// 首次从 0 开始同步时没有走补扫分支，这里补记标记，避免下次重复补扫。
	if !i.hasSyncState(assignmentBackfill) {
		if err := i.markSyncState(assignmentBackfill); err != nil {
			return err
		}
	}
	if !i.hasSyncState(assignmentStatusBackfill) {
		if err := i.markSyncState(assignmentStatusBackfill); err != nil {
			return err
		}
	}
	if !i.hasSyncState(studentAuthBackfill) {
		if err := i.markSyncState(studentAuthBackfill); err != nil {
			return err
		}
	}
	return nil
}

func (i *Indexer) saveAssignment(event Assignment) error {
	var assignment model.Assignment
	err := i.db.Where("chain_assignment_id = ?", event.ID).First(&assignment).Error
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
		if err := i.db.Create(&assignment).Error; err != nil {
			return err
		}
	} else if err := i.db.Save(&assignment).Error; err != nil {
		return err
	}
	if err := i.restoreAssignmentMetadata(&assignment, event); err != nil {
		return err
	}

	return i.db.Model(&model.Submission{}).
		Where("chain_assignment_id = ? AND assignment_id = 0", event.ID).
		Update("assignment_id", assignment.ID).Error
}

func (i *Indexer) saveAssignmentStatus(event AssignmentStatusChange) error {
	var assignment model.Assignment
	err := i.db.Where("chain_assignment_id = ?", event.AssignmentID).First(&assignment).Error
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
	return i.db.Model(&assignment).Update("status", status).Error
}

func (i *Indexer) saveStudentAuthorization(event StudentAuthorization) error {
	var user model.User
	err := i.db.Where("wallet_address = ?", event.Student).First(&user).Error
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
		return i.db.Create(&user).Error
	}

	updates := map[string]interface{}{"chain_authorized": event.Allowed}
	// 只有学生角色会随链上授权变化；教师/管理员的后端角色不应被链上学生角色覆盖。
	if event.Allowed && (user.Role == "" || user.Role == "student") {
		updates["role"] = "student"
	}
	return i.db.Model(&user).Updates(updates).Error
}

func (i *Indexer) saveSubmission(event SubmittedEvent) error {
	var user model.User
	userErr := i.db.Where("wallet_address = ?", event.Submitter).First(&user).Error
	if errors.Is(userErr, gorm.ErrRecordNotFound) {
		user = model.User{
			WalletAddress: event.Submitter,
			Role:          "student",
			Status:        "active",
		}
		if err := i.db.Create(&user).Error; err != nil {
			return err
		}
	} else if userErr != nil {
		return userErr
	}

	var assignment model.Assignment
	assignmentID := uint(0)
	if err := i.db.Where("chain_assignment_id = ?", event.AssignmentID).First(&assignment).Error; err == nil {
		assignmentID = assignment.ID
	}

	var submission model.Submission
	err := i.db.Where("chain_submission_id = ?", event.ID).First(&submission).Error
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
		return i.db.Create(&submission).Error
	}
	return i.db.Save(&submission).Error
}

func (i *Indexer) saveBatch(event BatchEvent) error {
	var batch model.Batch
	err := i.db.Where("chain_batch_id = ?", event.ID).First(&batch).Error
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
		return i.db.Create(&batch).Error
	}
	return i.db.Save(&batch).Error
}

// resetIndex 在检测到本地链重启（区块哈希变化）时清空链下索引，等待重新同步。
func (i *Indexer) resetIndex() error {
	return i.db.Transaction(func(tx *gorm.DB) error {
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

// restoreAssignmentMetadata 在重建索引后，按链上 ID + 标题 + 课程恢复教师补充信息，
// 避免链重启导致描述、课程关联与附件链接永久丢失。
func (i *Indexer) restoreAssignmentMetadata(assignment *model.Assignment, event Assignment) error {
	var state model.SyncState
	if err := i.db.Where("key = ?", assignmentMetadataBackupKey).First(&state).Error; err != nil {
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
		if err := i.db.Model(assignment).Updates(updates).Error; err != nil {
			return err
		}
		assignment.Description = item.Description
		assignment.CourseID = item.CourseID
		assignment.MetadataURI = item.MetadataURI
	}

	items = append(items[:match], items[match+1:]...)
	if len(items) == 0 {
		return i.db.Where("key = ?", assignmentMetadataBackupKey).Delete(&model.SyncState{}).Error
	}
	payload, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return i.db.Transaction(func(tx *gorm.DB) error {
		return upsertSyncState(tx, assignmentMetadataBackupKey, string(payload))
	})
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
	var state model.SyncState
	if err := i.db.Where("key = ?", checkpointKey).First(&state).Error; err == nil {
		var checkpoint indexerCheckpoint
		if json.Unmarshal([]byte(state.Value), &checkpoint) == nil {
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
	return i.db.Transaction(func(tx *gorm.DB) error {
		return upsertSyncState(tx, checkpointKey, string(payload))
	})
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
