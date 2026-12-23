package database

import (
	"errors"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"chainproof/backend/internal/model"
)

// Handles 持有 SQLite 的写连接与只读连接池；内存库场景下两者指向同一连接。
type Handles struct {
	Write     *gorm.DB
	Read      *gorm.DB
	closeOnce sync.Once
}

// Close 先关闭只读连接池，再对写连接做被动 WAL 检查点并关闭底层连接。
func (h *Handles) Close() error {
	if h == nil {
		return nil
	}
	var closeErr error
	h.closeOnce.Do(func() {
		var errs []error
		if h.Read != nil && h.Read != h.Write {
			if sqlDB, err := h.Read.DB(); err == nil {
				if err := sqlDB.Close(); err != nil {
					errs = append(errs, err)
				}
			}
		}
		if h.Write != nil {
			if sqlDB, err := h.Write.DB(); err == nil {
				_, _ = sqlDB.Exec("PRAGMA wal_checkpoint(PASSIVE)")
				if err := sqlDB.Close(); err != nil {
					errs = append(errs, err)
				}
			}
		}
		closeErr = errors.Join(errs...)
	})
	return closeErr
}

// Open 保留兼容签名，打开单写连接 SQLite 并完成自动迁移。
func Open(dsn string) (*gorm.DB, error) {
	db, err := openWriteDB(dsn)
	if err != nil {
		return nil, err
	}
	return db, nil
}

// OpenPair 打开读写分离的 SQLite 连接对（WAL 模式）；内存库自动回退为读写共用单连接。
func OpenPair(dsn string) (*Handles, error) {
	writeDB, err := openWriteDB(dsn)
	if err != nil {
		return nil, err
	}

	if isMemoryDSN(dsn) {
		return &Handles{Write: writeDB, Read: writeDB}, nil
	}

	readDSN := buildSQLiteDSN(dsn, true)
	readDB, err := gorm.Open(sqlite.Open(readDSN), &gorm.Config{
		Logger:      newGormLogger(),
		PrepareStmt: true,
	})
	if err != nil {
		if sqlDB, dbErr := writeDB.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
		return nil, err
	}

	if sqlDB, err := readDB.DB(); err == nil {
		sqlDB.SetMaxOpenConns(4)
		sqlDB.SetMaxIdleConns(2)
	}

	return &Handles{Write: writeDB, Read: readDB}, nil
}

func openWriteDB(dsn string) (*gorm.DB, error) {
	trimmed := strings.TrimSpace(dsn)
	mem := isMemoryDSN(trimmed)
	if !mem && !strings.HasPrefix(trimmed, "file:") {
		pathOnly, _ := splitRawPathAndQuery(trimmed)
		dir := filepath.Dir(pathOnly)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
		}
	}

	writeDSN := trimmed
	if mem {
		// modernc.org/sqlite 要求带查询参数的内存库使用 file::memory:?... 形式。
		if strings.HasPrefix(strings.ToLower(trimmed), ":memory:?") {
			writeDSN = "file:" + trimmed
		}
	} else {
		writeDSN = buildSQLiteDSN(trimmed, false)
	}

	db, err := gorm.Open(sqlite.Open(writeDSN), &gorm.Config{
		Logger:      newGormLogger(),
		PrepareStmt: true,
	})
	if err != nil {
		return nil, err
	}

	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	}

	if !isMemoryDSN(dsn) {
		if err := db.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
			log.Printf("sqlite journal_mode=WAL failed: %v", err)
		}
	}
	if err := db.Exec("PRAGMA busy_timeout=5000").Error; err != nil {
		log.Printf("sqlite busy_timeout failed: %v", err)
	}
	if err := db.Exec("PRAGMA foreign_keys=ON").Error; err != nil {
		log.Printf("sqlite foreign_keys failed: %v", err)
	}
	if !isMemoryDSN(dsn) {
		if err := db.Exec("PRAGMA synchronous=NORMAL").Error; err != nil {
			log.Printf("sqlite synchronous=NORMAL failed: %v", err)
		}
		if err := db.Exec("PRAGMA cache_size=-8000").Error; err != nil {
			log.Printf("sqlite cache_size failed: %v", err)
		}
		if err := db.Exec("PRAGMA temp_store=MEMORY").Error; err != nil {
			log.Printf("sqlite temp_store failed: %v", err)
		}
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
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
		return nil, err
	}

	return db, nil
}

func newGormLogger() logger.Interface {
	return logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             300 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			Colorful:                  false,
		},
	)
}

// isMemoryDSN 严格按 SQLite URI/DSN 语义判断内存库，避免普通路径中包含 "mode=memory" 子串被误判，
// 同时兼容 ":memory:"、":memory:?cache=shared"、"file::memory:" 及 "file:...?mode=memory"。
func isMemoryDSN(dsn string) bool {
	trimmed := strings.TrimSpace(dsn)
	lower := strings.ToLower(trimmed)
	if lower == ":memory:" || strings.HasPrefix(lower, ":memory:?") {
		return true
	}
	if strings.HasPrefix(lower, "file:") {
		rest := trimmed[len("file:"):]
		pathPart := rest
		queryPart := ""
		if idx := strings.IndexByte(rest, '?'); idx >= 0 {
			pathPart = rest[:idx]
			queryPart = rest[idx+1:]
		}
		if strings.EqualFold(pathPart, ":memory:") {
			return true
		}
		if queryPart != "" {
			if params, err := url.ParseQuery(queryPart); err == nil {
				if strings.EqualFold(params.Get("mode"), "memory") {
					return true
				}
			}
		}
	}
	return false
}

// isLikelySQLiteQuery 判断 "?" 后的内容是否为 SQLite/modernc 驱动查询参数（而非文件名中的普通 "?" 字符）。
func isLikelySQLiteQuery(rawQuery string) bool {
	if rawQuery == "" || !strings.Contains(rawQuery, "=") {
		return false
	}
	params, err := url.ParseQuery(rawQuery)
	if err != nil || len(params) == 0 {
		return false
	}
	for k := range params {
		switch strings.ToLower(k) {
		case "_pragma", "_txlock", "_time_format", "mode", "cache", "immutable", "vfs", "psow", "nolock":
			return true
		}
	}
	return false
}

// splitRawPathAndQuery 兼容历史未加 file: 前缀但附带 ?_pragma=... 等参数的路径写法，同时保留含 ? 文件名的转义。
func splitRawPathAndQuery(raw string) (pathPart, queryPart string) {
	if idx := strings.IndexByte(raw, '?'); idx >= 0 {
		candidateQuery := raw[idx+1:]
		if isLikelySQLiteQuery(candidateQuery) {
			return raw[:idx], candidateQuery
		}
	}
	return raw, ""
}

// escapeSQLiteURIPath 按 SQLite URI 规范仅转义普通文件路径中的 %、?、#，保留 / 与盘符。
func escapeSQLiteURIPath(path string) string {
	slashPath := filepath.ToSlash(path)
	var b strings.Builder
	b.Grow(len(slashPath))
	for i := 0; i < len(slashPath); i++ {
		switch slashPath[i] {
		case '%':
			b.WriteString("%25")
		case '?':
			b.WriteString("%3F")
		case '#':
			b.WriteString("%23")
		default:
			b.WriteByte(slashPath[i])
		}
	}
	return b.String()
}

// buildSQLiteDSN 统一以 URI 参数追加连接级 PRAGMA（确保连接池中每条连接都生效）。
// 普通文件系统路径按 SQLite URI 规则转义 %/?/#；显式 file: URI 或附带 SQLite 查询参数的路径保留原有查询语义。
func buildSQLiteDSN(rawDSN string, readOnly bool) string {
	trimmed := strings.TrimSpace(rawDSN)
	base := trimmed
	queryStr := ""

	if strings.HasPrefix(strings.ToLower(trimmed), "file:") {
		if idx := strings.IndexByte(trimmed, '?'); idx >= 0 {
			queryStr = trimmed[idx+1:]
			base = trimmed[:idx]
		}
	} else {
		pathPart, existingQuery := splitRawPathAndQuery(trimmed)
		base = "file:" + escapeSQLiteURIPath(pathPart)
		queryStr = existingQuery
	}

	params, err := url.ParseQuery(queryStr)
	if err != nil {
		params = url.Values{}
	}

	pragmas := []string{
		"busy_timeout(5000)",
		"foreign_keys(ON)",
		"synchronous(NORMAL)",
		"cache_size(-8000)",
		"temp_store(MEMORY)",
	}
	existing := params["_pragma"]
	hasPragma := func(prefix string) bool {
		for _, item := range existing {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(item)), prefix) {
				return true
			}
		}
		return false
	}
	for _, p := range pragmas {
		prefix := strings.ToLower(strings.SplitN(p, "(", 2)[0]) + "("
		if !hasPragma(prefix) {
			params.Add("_pragma", p)
		}
	}
	if readOnly {
		params.Set("mode", "ro")
	}

	return base + "?" + params.Encode()
}
