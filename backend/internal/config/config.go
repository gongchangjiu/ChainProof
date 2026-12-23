package config

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const DefaultJWTSecret = "dev-secret-change-me"

// Config 汇总后端运行所需的配置，全部来自环境变量，便于本地演示与生产部署。
type Config struct {
	Env                     string
	HTTPPort                string
	DatabaseDSN             string
	ChainRPCURL             string
	ChainID                 int64
	ContractAddress         string
	ContractABIPath         string
	JWTSecret               string
	JWTExpiry               time.Duration
	UploadDir               string
	MaxUploadBytes          int64
	CORSOrigins             []string
	IndexerEnabled          bool
	IndexerInterval         time.Duration
	WebDir                  string
	WebEnabled              bool
	HandoverRPCURL          string
	HandoverDeploymentFile  string
	HandoverSenderAddress   string
	HandoverReceiverAddress string

	// RedisAddr 为空时使用进程内限流；配置后多实例共享限流计数。
	RedisAddr     string
	RedisPassword string
	RedisDB       int

	BootstrapTeacher  string
	BootstrapStudents []string
}

func Load() Config {
	cwd, _ := os.Getwd()
	baseDir := resolveBaseDir(cwd)

	cfg := Config{
		Env:                     env("APP_ENV", "dev"),
		HTTPPort:                env("HTTP_PORT", "18080"),
		DatabaseDSN:             resolvePath(baseDir, env("DATABASE_URL", "./data/chainproof.db")),
		ChainRPCURL:             env("CHAIN_RPC_URL", "http://127.0.0.1:8545"),
		ChainID:                 envInt64("CHAIN_ID", 31337),
		ContractAddress:         env("CONTRACT_ADDRESS", ""),
		ContractABIPath:         resolvePath(baseDir, env("CONTRACT_ABI_PATH", "../src/deployment.json")),
		JWTSecret:               env("JWT_SECRET", DefaultJWTSecret),
		JWTExpiry:               envDuration("JWT_EXPIRY", 2*time.Hour),
		UploadDir:               resolvePath(baseDir, env("UPLOAD_DIR", "./data/uploads")),
		MaxUploadBytes:          envInt64("MAX_UPLOAD_MB", 50) * 1024 * 1024,
		CORSOrigins:             splitCSV(env("CORS_ORIGINS", "http://127.0.0.1:5173")),
		IndexerEnabled:          envBool("INDEXER_ENABLED", true),
		IndexerInterval:         envDuration("INDEXER_INTERVAL", 3*time.Second),
		WebDir:                  resolvePath(baseDir, env("WEB_DIR", "../dist")),
		WebEnabled:              envBool("WEB_ENABLED", true),
		HandoverRPCURL:          env("HANDOVER_RPC_URL", "http://127.0.0.1:18545"),
		HandoverDeploymentFile:  resolvePath(baseDir, env("HANDOVER_DEPLOYMENT_FILE", "")),
		HandoverSenderAddress:   env("HANDOVER_SENDER_ADDRESS", ""),
		HandoverReceiverAddress: env("HANDOVER_RECEIVER_ADDRESS", ""),
		RedisAddr:               env("REDIS_ADDR", ""),
		RedisPassword:           env("REDIS_PASSWORD", ""),
		RedisDB:                 int(envInt64("REDIS_DB", 0)),
		BootstrapTeacher:        env("BOOTSTRAP_TEACHER_ADDRESS", ""),
		BootstrapStudents:       splitCSV(env("BOOTSTRAP_STUDENT_ADDRESSES", "")),
	}
	log.Printf(
		"config: base=%s database=%s web=%s upload=%s abi=%s",
		baseDir, cfg.DatabaseDSN, cfg.WebDir, cfg.UploadDir, cfg.ContractABIPath,
	)
	return cfg
}

// ValidateHandover protects the private PDF routes before the HTTP server starts.
func (cfg Config) ValidateHandover() error {
	if strings.TrimSpace(cfg.HandoverDeploymentFile) == "" {
		return nil
	}
	secret := strings.TrimSpace(cfg.JWTSecret)
	if len(secret) < 32 || strings.EqualFold(secret, DefaultJWTSecret) || strings.EqualFold(secret, "replace-with-random-secret") {
		return errors.New("JWT_SECRET must be a generated secret of at least 32 bytes when HANDOVER_DEPLOYMENT_FILE is set")
	}
	return nil
}

// resolveBaseDir 确定相对路径的基准目录：在 backend/ 下启动时就是当前目录，
// 在仓库根或更深子目录启动时，向上查找含 backend/go.mod 的仓库根并返回 backend/。
func resolveBaseDir(cwd string) string {
	if _, err := os.Stat(filepath.Join(cwd, "go.mod")); err == nil {
		return cwd
	}
	for dir := cwd; ; {
		backendDir := filepath.Join(dir, "backend")
		if _, err := os.Stat(filepath.Join(backendDir, "go.mod")); err == nil {
			return backendDir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return cwd
		}
		dir = parent
	}
}

func resolvePath(baseDir, value string) string {
	if value == "" || filepath.IsAbs(value) || value == ":memory:" || strings.HasPrefix(value, "file:") {
		return value
	}
	return filepath.Clean(filepath.Join(baseDir, value))
}

func env(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func envInt64(key string, fallback int64) int64 {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fallback
	}
	return parsed
}

func envBool(key string, fallback bool) bool {
	value := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if value == "" {
		return fallback
	}
	return value == "1" || value == "true" || value == "yes" || value == "on"
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func splitCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}
