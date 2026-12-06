package chain

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"chainproof/backend/internal/database"
	"chainproof/backend/internal/model"
)

func newIndexerTestDB(t *testing.T) (*gorm.DB, *Indexer) {
	t.Helper()
	dsn := fmt.Sprintf("file:indexer-test-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db, &Indexer{db: db}
}

func TestCheckpointIsStoredAtomically(t *testing.T) {
	_, indexer := newIndexerTestDB(t)

	if err := indexer.setCheckpoint(12, "0xabc"); err != nil {
		t.Fatal(err)
	}
	block, hash := indexer.checkpoint()
	if block != 12 || hash != "0xabc" {
		t.Fatalf("unexpected checkpoint: %d %s", block, hash)
	}
}

func TestCheckpointFallsBackToLegacyKeys(t *testing.T) {
	db, indexer := newIndexerTestDB(t)

	if err := db.Create(&model.SyncState{Key: lastBlockKey, Value: "9"}).Error; err != nil {
		t.Fatal(err)
	}
	block, hash := indexer.checkpoint()
	if block != 9 || hash != "" {
		t.Fatalf("unexpected legacy checkpoint: %d %q", block, hash)
	}

	if err := db.Create(&model.SyncState{Key: lastBlockHashKey, Value: "0xdef"}).Error; err != nil {
		t.Fatal(err)
	}
	block, hash = indexer.checkpoint()
	if block != 9 || hash != "0xdef" {
		t.Fatalf("unexpected legacy checkpoint with hash: %d %q", block, hash)
	}
}

func TestSaveAssignmentStatusRetriesWhenAssignmentMissing(t *testing.T) {
	_, indexer := newIndexerTestDB(t)

	err := indexer.saveAssignmentStatus(AssignmentStatusChange{AssignmentID: 99, Active: false})
	if err == nil {
		t.Fatal("expected missing assignment to return an error so sync retries")
	}
}

func TestAssignmentMetadataSurvivesReset(t *testing.T) {
	db, indexer := newIndexerTestDB(t)

	deadline := time.Unix(1_800_000_000, 0)
	if err := db.Create(&model.Assignment{
		ChainAssignmentID: 7,
		Title:             "区块链实验",
		Course:            "区块链技术与应用",
		Creator:           "0x0000000000000000000000000000000000000001",
		Deadline:          &deadline,
		Status:            "active",
		Description:       "提交实验报告与源码",
		CourseID:          3,
		MetadataURI:       "https://example.com/spec.pdf",
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := indexer.resetIndex(); err != nil {
		t.Fatal(err)
	}

	var count int64
	if err := db.Model(&model.Assignment{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("assignments not cleared: %d", count)
	}

	// 链重启后相同 ID/标题/课程重新建索引，链下补充信息应自动恢复。
	err := indexer.saveAssignment(Assignment{
		ID:      7,
		Title:   "区块链实验",
		Course:  "区块链技术与应用",
		Creator: "0x0000000000000000000000000000000000000001",
	})
	if err != nil {
		t.Fatal(err)
	}

	var restored model.Assignment
	if err := db.Where("chain_assignment_id = ?", 7).First(&restored).Error; err != nil {
		t.Fatal(err)
	}
	if restored.Description != "提交实验报告与源码" || restored.CourseID != 3 ||
		restored.MetadataURI != "https://example.com/spec.pdf" {
		t.Fatalf("metadata not restored: %+v", restored)
	}
	if indexer.hasSyncState(assignmentMetadataBackupKey) {
		t.Fatal("metadata backup should be consumed after restore")
	}
}

func TestResetIndexClearsCheckpointAndData(t *testing.T) {
	db, indexer := newIndexerTestDB(t)

	if err := db.Create(&model.Submission{ChainSubmissionID: 1, FileHash: "0x01"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := indexer.setCheckpoint(5, "0xhash"); err != nil {
		t.Fatal(err)
	}
	if err := indexer.markSyncState(assignmentBackfill); err != nil {
		t.Fatal(err)
	}

	if err := indexer.resetIndex(); err != nil {
		t.Fatal(err)
	}
	block, hash := indexer.checkpoint()
	if block != 0 || hash != "" {
		t.Fatalf("checkpoint not cleared: %d %q", block, hash)
	}
	if indexer.hasSyncState(assignmentBackfill) {
		t.Fatal("backfill marker not cleared")
	}
	var count int64
	if err := db.Model(&model.Submission{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("submissions not cleared: %d", count)
	}
}
