package database

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"chainproof/backend/internal/model"
)

func TestOpenPairDiskConcurrentReadWriteAndClose(t *testing.T) {
	dir, err := os.MkdirTemp("", "chainproof-db-pair-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for i := 0; i < 10; i++ {
			if err := os.RemoveAll(dir); err == nil {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Errorf("failed to remove temp dir %s after Close()", dir)
	}()

	dsn := filepath.Join(dir, "pair.db")
	handles, err := OpenPair(dsn)
	if err != nil {
		t.Fatalf("OpenPair failed: %v", err)
	}
	if handles.Write == handles.Read {
		t.Fatal("expected distinct Write and Read handles for disk database")
	}

	var mode string
	if err := handles.Write.Raw("PRAGMA journal_mode").Scan(&mode).Error; err != nil {
		t.Fatalf("read journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", mode)
	}

	var fk int
	if err := handles.Read.Raw("PRAGMA foreign_keys").Scan(&fk).Error; err != nil {
		t.Fatalf("read foreign_keys on Read: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1 on Read pool, got %d", fk)
	}

	user := model.User{WalletAddress: "0x1111111111111111111111111111111111111111", Role: "student", Status: "active"}
	if err := handles.Write.Create(&user).Error; err != nil {
		t.Fatalf("write user: %v", err)
	}

	// 只读连接池并发读 + 写连接并发写
	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				var count int64
				if err := handles.Read.Model(&model.User{}).Count(&count).Error; err != nil {
					errCh <- err
					return
				}
				if count < 1 {
					errCh <- fmt.Errorf("expected at least 1 user, got %d", count)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 10; j++ {
			u := model.User{
				WalletAddress: fmt.Sprintf("0x%040x", j+100),
				Role:          "student",
				Status:        "active",
			}
			if err := handles.Write.Create(&u).Error; err != nil {
				errCh <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent read/write failed: %v", err)
	}

	// 验证 Read 连接拒绝写入
	if err := handles.Read.Create(&model.User{
		WalletAddress: "0x2222222222222222222222222222222222222222",
		Role:          "student",
		Status:        "active",
	}).Error; err == nil {
		t.Fatal("expected Read pool to reject writes")
	}

	if err := handles.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	// 幂等 Close
	if err := handles.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}

func TestOpenPairMemoryFallback(t *testing.T) {
	cases := []string{
		":memory:",
		":memory:?cache=shared",
		"file::memory:",
		"file::memory:?cache=shared",
		"file:chainproof-mem-test?mode=memory&cache=shared",
	}
	for _, dsn := range cases {
		handles, err := OpenPair(dsn)
		if err != nil {
			t.Fatalf("OpenPair(%q): %v", dsn, err)
		}
		if handles.Write != handles.Read {
			t.Fatalf("expected Write == Read for memory dsn %q", dsn)
		}
		u := model.User{WalletAddress: "0x3333333333333333333333333333333333333333", Role: "student", Status: "active"}
		if err := handles.Write.Create(&u).Error; err != nil {
			t.Fatalf("create in %q: %v", dsn, err)
		}
		var found model.User
		if err := handles.Read.First(&found, u.ID).Error; err != nil {
			t.Fatalf("read in %q: %v", dsn, err)
		}
		if err := handles.Close(); err != nil {
			t.Fatalf("close %q: %v", dsn, err)
		}
	}
}

func TestOpenPairModeMemoryDirectoryAndQueryDSN(t *testing.T) {
	// 普通目录名包含 "mode=memory" 不应被误判为内存库
	modeDir := filepath.Join(t.TempDir(), "mode=memory-dir")
	diskPath := filepath.Join(modeDir, "app.db")
	handles, err := OpenPair(diskPath)
	if err != nil {
		t.Fatalf("OpenPair(%q) failed: %v", diskPath, err)
	}
	if handles.Write == handles.Read {
		t.Fatalf("expected disk Write/Read split for path containing mode=memory dir")
	}
	if err := handles.Close(); err != nil {
		t.Fatalf("close failed: %v", err)
	}
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected disk db file at %q: %v", diskPath, err)
	}

	// 非 file: 前缀但携带合法 SQLite 查询参数的路径仍可正常打开
	queryPath := filepath.Join(t.TempDir(), "probe.db") + "?_pragma=busy_timeout(3000)"
	qHandles, err := OpenPair(queryPath)
	if err != nil {
		t.Fatalf("OpenPair(%q) failed: %v", queryPath, err)
	}
	if err := qHandles.Write.Create(&model.User{
		WalletAddress: "0x5555555555555555555555555555555555555555",
		Role:          "student",
		Status:        "active",
	}).Error; err != nil {
		t.Fatalf("write to queryPath failed: %v", err)
	}
	if err := qHandles.Close(); err != nil {
		t.Fatalf("close queryPath failed: %v", err)
	}
}

func TestModelCompositeIndexesHaveNoDuplicateColumns(t *testing.T) {
	handles, err := OpenPair(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer handles.Close()

	var indexDefs []struct {
		Name string
		SQL  string
	}
	if err := handles.Write.Raw(`SELECT name, COALESCE(sql, '') AS sql FROM sqlite_master WHERE type='index'`).Scan(&indexDefs).Error; err != nil {
		t.Fatal(err)
	}
	for _, idx := range indexDefs {
		if strings.Contains(idx.SQL, "`user_id`,`id`,`user_id`") || strings.Contains(idx.SQL, "user_id, id, user_id") {
			t.Fatalf("duplicate column in index %s: %s", idx.Name, idx.SQL)
		}
	}
}

func TestOpenPairSpecialCharacterFilePaths(t *testing.T) {
	dir := t.TempDir()
	names := []string{
		"proof#1.db",
		"proof%20abc.db",
	}
	for _, name := range names {
		fullPath := filepath.Join(dir, name)
		handles, err := OpenPair(fullPath)
		if err != nil {
			t.Fatalf("OpenPair(%q) failed: %v", fullPath, err)
		}
		if err := handles.Write.Create(&model.User{
			WalletAddress: "0x4444444444444444444444444444444444444444",
			Role:          "student",
			Status:        "active",
		}).Error; err != nil {
			t.Fatalf("write to %q failed: %v", fullPath, err)
		}
		var fk int
		if err := handles.Read.Raw("PRAGMA foreign_keys").Scan(&fk).Error; err != nil || fk != 1 {
			t.Fatalf("expected foreign_keys=1 on %q, got %d (%v)", fullPath, fk, err)
		}
		if err := handles.Close(); err != nil {
			t.Fatalf("close %q failed: %v", fullPath, err)
		}

		// 必须真正创建指定文件名，而不是被 URI 截断为 proof 或解码为 proof abc.db
		if _, err := os.Stat(fullPath); err != nil {
			t.Fatalf("expected database file at exact path %q: %v", fullPath, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "proof")); err == nil {
		t.Fatal("unexpected truncated database file 'proof' created for 'proof#1.db'")
	}
	if _, err := os.Stat(filepath.Join(dir, "proof abc.db")); err == nil {
		t.Fatal("unexpected percent-decoded database file 'proof abc.db' created for 'proof%20abc.db'")
	}
}
