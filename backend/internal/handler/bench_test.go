package handler

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"chainproof/backend/internal/auth"
	"chainproof/backend/internal/config"
	"chainproof/backend/internal/database"
	"chainproof/backend/internal/merkle"
	"chainproof/backend/internal/model"
)

func BenchmarkFindProofForSubmissionMiss100Batches(b *testing.B) {
	dir, err := os.MkdirTemp("", "chainproof-bench-*")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		for attempt := 0; attempt < 10; attempt++ {
			if err := os.RemoveAll(dir); err == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})

	cfg := config.Config{
		HTTPPort:        "0",
		DatabaseDSN:     filepath.Join(dir, "bench.db"),
		JWTSecret:       "bench-secret",
		JWTExpiry:       time.Hour,
		UploadDir:       filepath.Join(dir, "uploads"),
		MaxUploadBytes:  1 << 20,
		IndexerEnabled:  false,
		IndexerInterval: time.Second,
	}
	handles, err := database.OpenPair(cfg.DatabaseDSN)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		_ = handles.Close()
	})
	db := handles.Write

	// 构造 100 个已锚定批次，每批 20 条记录
	for batchIdx := 1; batchIdx <= 100; batchIdx++ {
		entries := make([]merkle.Entry, 20)
		for j := 0; j < 20; j++ {
			sid := uint64((batchIdx-1)*20 + j + 1)
			entries[j] = merkle.Entry{
				SubmissionID: sid,
				AssignmentID: 1,
				FileHash:     common.HexToHash(fmt.Sprintf("0x%064x", sid)),
				Submitter:    common.HexToAddress("0x70997970C51812dc3A010C7d01b50e0d17dc79C8"),
				Timestamp:    1700000000 + sid,
			}
		}
		root, layers, err := merkle.Build(entries)
		if err != nil {
			b.Fatal(err)
		}
		batch := model.Batch{
			ChainBatchID: uint64(batchIdx),
			Root:         root.Hex(),
			Count:        len(entries),
			BlockTime:    time.Now().UTC(),
		}
		if err := db.Create(&batch).Error; err != nil {
			b.Fatal(err)
		}
		manifestEntries := make([]merkle.ManifestEntry, len(entries))
		for j, e := range entries {
			proof := merkle.Proof(layers, j)
			proofHex := make([]string, len(proof))
			for k, p := range proof {
				proofHex[k] = p.Hex()
			}
			manifestEntries[j] = merkle.ManifestEntry{
				SubmissionID: e.SubmissionID,
				AssignmentID: e.AssignmentID,
				FileName:     fmt.Sprintf("doc-%d.pdf", e.SubmissionID),
				FileHash:     common.BytesToHash(e.FileHash[:]).Hex(),
				Submitter:    e.Submitter.Hex(),
				Timestamp:    e.Timestamp,
				Leaf:         layers[0][j].Hex(),
				Proof:        proofHex,
			}
		}
		manifest := merkle.Manifest{
			Version:   1,
			Root:      root.Hex(),
			Count:     len(manifestEntries),
			CreatedAt: time.Now().UTC(),
			Entries:   manifestEntries,
		}
		raw, err := json.Marshal(manifest)
		if err != nil {
			b.Fatal(err)
		}
		if err := db.Create(&model.BatchManifest{
			BatchID:      batch.ID,
			ManifestJSON: string(raw),
		}).Error; err != nil {
			b.Fatal(err)
		}
	}

	server := NewWithReadDB(cfg, handles.Write, handles.Read, auth.NewManager(cfg.JWTSecret, cfg.JWTExpiry), nil)
	b.Cleanup(server.Close)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := server.findProofForSubmission(999999); ok {
			b.Fatal("expected miss")
		}
	}
}

func BenchmarkFindProofForSubmissionHitEarliest100Batches(b *testing.B) {
	dir, err := os.MkdirTemp("", "chainproof-bench-hit-*")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		for attempt := 0; attempt < 10; attempt++ {
			if err := os.RemoveAll(dir); err == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})

	cfg := config.Config{
		HTTPPort:        "0",
		DatabaseDSN:     filepath.Join(dir, "bench.db"),
		JWTSecret:       "bench-secret",
		JWTExpiry:       time.Hour,
		UploadDir:       filepath.Join(dir, "uploads"),
		MaxUploadBytes:  1 << 20,
		IndexerEnabled:  false,
		IndexerInterval: time.Second,
	}
	handles, err := database.OpenPair(cfg.DatabaseDSN)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = handles.Close() })
	server := NewWithReadDB(cfg, handles.Write, handles.Read, auth.NewManager(cfg.JWTSecret, cfg.JWTExpiry), nil)
	b.Cleanup(server.Close)
	db := handles.Write

	// 模拟前端全量锚定：100 个批次均包含 submission 1，测量最早记录的命中延迟与分配
	fileHashHex := "0x1111111111111111111111111111111111111111111111111111111111111111"
	submitterHex := "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	entry := merkle.Entry{
		SubmissionID: 1,
		AssignmentID: 1,
		FileHash:     common.HexToHash(fileHashHex),
		Submitter:    common.HexToAddress(submitterHex),
		Timestamp:    1700000000,
	}
	root, layers, err := merkle.Build([]merkle.Entry{entry})
	if err != nil {
		b.Fatal(err)
	}
	leaf := layers[0][0]
	for i := 1; i <= 100; i++ {
		batch := model.Batch{
			ChainBatchID: uint64(i),
			Root:         root.Hex(),
			Count:        1,
			TxHash:       fmt.Sprintf("0x%064x", i+5000),
		}
		if err := db.Create(&batch).Error; err != nil {
			b.Fatal(err)
		}
		if err := db.Create(&model.BatchManifestEntry{
			BatchID:      batch.ID,
			SubmissionID: 1,
			AssignmentID: 1,
			FileName:     "early.pdf",
			FileHash:     fileHashHex,
			Submitter:    submitterHex,
			Timestamp:    entry.Timestamp,
			Leaf:         leaf.Hex(),
			ProofJSON:    "[]",
		}).Error; err != nil {
			b.Fatal(err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := server.findProofForSubmission(1); !ok {
			b.Fatal("expected hit")
		}
	}
}

func TestExplainQueryPlans(t *testing.T) {
	_, db, _ := newTestServer(t, "0x70997970C51812dc3A010C7d01b50e0d17dc79C8")
	queries := []struct {
		name string
		sql  string
	}{
		{"submissions_by_assign", "EXPLAIN QUERY PLAN SELECT * FROM submissions WHERE assignment_id = 1 ORDER BY chain_submission_id DESC LIMIT 20"},
		{"submissions_by_user", "EXPLAIN QUERY PLAN SELECT * FROM submissions WHERE user_id = 1 ORDER BY chain_submission_id DESC LIMIT 20"},
		{"submissions_by_hash", "EXPLAIN QUERY PLAN SELECT * FROM submissions WHERE file_hash = '0xabc' ORDER BY chain_submission_id ASC LIMIT 1"},
		{"appeals_by_status", "EXPLAIN QUERY PLAN SELECT * FROM appeals WHERE status = 'pending' ORDER BY id DESC LIMIT 20"},
		{"notifications_unread", "EXPLAIN QUERY PLAN SELECT * FROM notifications WHERE user_id = 1 AND read_at IS NULL ORDER BY id DESC"},
		{"audit_logs_by_action", "EXPLAIN QUERY PLAN SELECT * FROM audit_logs WHERE action = 'login' ORDER BY id DESC LIMIT 20"},
		{"bme_by_submission", "EXPLAIN QUERY PLAN SELECT * FROM batch_manifest_entries WHERE submission_id = 1 ORDER BY batch_id DESC LIMIT 1"},
		{"auth_nonces_lookup", "EXPLAIN QUERY PLAN SELECT * FROM auth_nonces WHERE address = '0xabc' AND used_at IS NULL AND expires_at > '2026-01-01' ORDER BY created_at DESC"},
	}
	for _, q := range queries {
		rows, err := db.Raw(q.sql).Rows()
		if err != nil {
			t.Fatalf("%s: %v", q.name, err)
		}
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatalf("%s scan: %v", q.name, err)
			}
			t.Logf("%-24s => %s", q.name, detail)
		}
		_ = rows.Close()
	}
}
