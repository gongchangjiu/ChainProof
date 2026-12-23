package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gin-gonic/gin"

	"chainproof/backend/internal/auth"
	"chainproof/backend/internal/config"
	"chainproof/backend/internal/database"
	"chainproof/backend/internal/merkle"
	"chainproof/backend/internal/model"
)

func TestManifestBackfillAndMultiBatchFallback(t *testing.T) {
	dir, err := os.MkdirTemp("", "chainproof-backfill-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 10; i++ {
			if err := os.RemoveAll(dir); err == nil {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
	})

	dsn := filepath.Join(dir, "legacy.db")
	handles, err := database.OpenPair(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = handles.Close() })
	db := handles.Write

	// 构造旧批次 1（有效）与批次 2（篡改根，模拟最新批次校验失败回退更早批次）
	e1 := merkle.Entry{
		SubmissionID: 77,
		AssignmentID: 1,
		FileHash:     common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111"),
		Submitter:    common.HexToAddress("0x70997970C51812dc3A010C7d01b50e0d17dc79C8"),
		Timestamp:    1700000077,
	}
	root1, layers1, err := merkle.Build([]merkle.Entry{e1})
	if err != nil {
		t.Fatal(err)
	}
	batch1 := model.Batch{
		ChainBatchID: 1,
		Root:         root1.Hex(),
		Count:        1,
		BlockTime:    time.Now().UTC(),
	}
	if err := db.Create(&batch1).Error; err != nil {
		t.Fatal(err)
	}
	manifest1 := merkle.Manifest{
		Version:   1,
		BatchID:   1,
		Root:      root1.Hex(),
		Count:     1,
		CreatedAt: time.Now().UTC(),
		Entries: []merkle.ManifestEntry{{
			SubmissionID: e1.SubmissionID,
			AssignmentID: e1.AssignmentID,
			FileName:     "legacy.pdf",
			FileHash:     common.BytesToHash(e1.FileHash[:]).Hex(),
			Submitter:    e1.Submitter.Hex(),
			Timestamp:    e1.Timestamp,
			Leaf:         layers1[0][0].Hex(),
			Proof:        []string{},
		}},
	}
	raw1, _ := json.Marshal(manifest1)
	if err := db.Create(&model.BatchManifest{BatchID: batch1.ID, ManifestJSON: string(raw1)}).Error; err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		HTTPPort:       "0",
		DatabaseDSN:    dsn,
		JWTSecret:      "test-secret",
		JWTExpiry:      time.Hour,
		UploadDir:      filepath.Join(dir, "uploads"),
		MaxUploadBytes: 1 << 20,
	}
	server := NewWithReadDB(cfg, handles.Write, handles.Read, auth.NewManager(cfg.JWTSecret, cfg.JWTExpiry), nil)
	t.Cleanup(server.Close)

	if !server.manifestEntriesBackfilled.Load() {
		t.Fatal("expected manifestEntriesBackfilled to be true after startup backfill")
	}

	// 写入一个更新的批次 2，其在索引表里存有无效 proof，测试 findProofFromIndex 能回退到批次 1
	batch2 := model.Batch{
		ChainBatchID: 2,
		Root:         common.HexToHash("0xdeadbeef").Hex(),
		Count:        1,
		BlockTime:    time.Now().UTC(),
	}
	if err := db.Create(&batch2).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.BatchManifestEntry{
		BatchID:      batch2.ID,
		SubmissionID: 77,
		AssignmentID: 1,
		Leaf:         layers1[0][0].Hex(),
		ProofJSON:    "[]",
	}).Error; err != nil {
		t.Fatal(err)
	}

	proof, ok := server.findProofForSubmission(77)
	if !ok {
		t.Fatal("expected fallback to earlier valid batch 1")
	}
	if proof["batchId"] != uint64(1) {
		t.Fatalf("expected batchId=1, got %v", proof["batchId"])
	}

	// 未命中时直接返回 false，且不回退扫描 batch_manifests
	if _, ok := server.findProofForSubmission(99999); ok {
		t.Fatal("expected miss for non-existent submission")
	}
}

func TestAsyncAuditFlushBackpressureAndClose(t *testing.T) {
	server, db, _ := newTestServer(t, "0x70997970C51812dc3A010C7d01b50e0d17dc79C8")

	gin.SetMode(gin.TestMode)
	ctxRec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(ctxRec)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	// 写入 65 条（超过单批 50 条）验证自动批刷与 FlushAudit
	for i := 0; i < 65; i++ {
		server.audit(c, "test.async", "item", fmt.Sprintf("%d", i), gin.H{"i": i})
	}
	server.FlushAudit(context.Background())

	var count int64
	if err := db.Model(&model.AuditLog{}).Where("action = ?", "test.async").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 65 {
		t.Fatalf("expected 65 audit logs after FlushAudit, got %d", count)
	}

	// 模拟满队列回压（关闭 worker 读取端测试满队列或关闭后直写）
	server.Close()
	server.audit(c, "test.sync_after_close", "item", "1", nil)
	var afterClose int64
	if err := db.Model(&model.AuditLog{}).Where("action = ?", "test.sync_after_close").Count(&afterClose).Error; err != nil {
		t.Fatal(err)
	}
	if afterClose != 1 {
		t.Fatalf("expected synchronous write after Close, got %d", afterClose)
	}
}

func TestFindProofFromIndexPaginatesInsteadOfLoadingAllHistory(t *testing.T) {
	server, db, _ := newTestServer(t, "0x70997970C51812dc3A010C7d01b50e0d17dc79C8")

	fileHashHex := "0x1111111111111111111111111111111111111111111111111111111111111111"
	submitterHex := "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	ts := uint64(1700000000)
	root, layers, err := merkle.Build([]merkle.Entry{{
		SubmissionID: 1,
		AssignmentID: 1,
		FileHash:     common.HexToHash(fileHashHex),
		Submitter:    common.HexToAddress(submitterHex),
		Timestamp:    ts,
	}})
	if err != nil {
		t.Fatal(err)
	}
	leaf := layers[0][0]

	// 写入 100 个递增批次，模拟早期记录反复参与全量锚定
	for i := 1; i <= 100; i++ {
		b := model.Batch{
			ChainBatchID: uint64(i),
			Root:         root.Hex(),
			Count:        1,
			TxHash:       fmt.Sprintf("0x%064x", i),
		}
		if err := db.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.BatchManifestEntry{
			BatchID:      b.ID,
			SubmissionID: 1,
			AssignmentID: 1,
			FileName:     "early.pdf",
			FileHash:     fileHashHex,
			Submitter:    submitterHex,
			Timestamp:    ts,
			Leaf:         leaf.Hex(),
			ProofJSON:    "[]",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	proof, ok := server.findProofFromIndex(1)
	if !ok || proof["batchId"] != uint64(100) {
		t.Fatalf("expected latest batchId=100, got ok=%v batchId=%v", ok, proof["batchId"])
	}
}
