package database

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"chainproof/backend/internal/model"
)

// Open 打开 SQLite（纯 Go 驱动，避免 Windows 下 CGO 依赖）并自动迁移。
func Open(dsn string) (*gorm.DB, error) {
	if dsn != ":memory:" && !strings.HasPrefix(dsn, "file:") {
		dir := filepath.Dir(dsn)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
		}
	}

	gormLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             300 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			Colorful:                  false,
		},
	)

	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormLogger,
	})
	if err != nil {
		return nil, err
	}

	// SQLite 默认的 rollback journal 在索引器与 API 并发写入时容易报 database is locked。
	// 演示环境使用单连接 + WAL + busy_timeout，避免锁冲突并允许读操作并发。
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		log.Printf("sqlite journal_mode=WAL failed: %v", err)
	}
	if err := db.Exec("PRAGMA busy_timeout=5000").Error; err != nil {
		log.Printf("sqlite busy_timeout failed: %v", err)
	}
	if err := db.Exec("PRAGMA foreign_keys=ON").Error; err != nil {
		log.Printf("sqlite foreign_keys failed: %v", err)
	}

	if err := db.AutoMigrate(
		&model.User{},
		&model.AuthNonce{},
		&model.Course{},
		&model.Assignment{},
		&model.FileAsset{},
		&model.Submission{},
		&model.SimilarityReport{},
		&model.Batch{},
		&model.BatchManifest{},
		&model.BatchManifestEntry{},
		&model.AuditLog{},
		&model.Appeal{},
		&model.Notification{},
		&model.SyncState{},
		&model.HandoverVersion{},
		&model.HandoverBatch{},
	); err != nil {
		return nil, err
	}

	return db, nil
}
