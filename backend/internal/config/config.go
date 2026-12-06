package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config 汇总后端运行所需的配置，全部来自环境变量，便于本地演示与生产部署。
type Config struct {
	Env             string
	HTTPPort        string
	DatabaseDSN     string
	ChainRPCURL     string
	ChainID         int64
	ContractAddress string
	ContractABIPath string
	JWTSecret       string
	JWTExpiry       time.Duration
	UploadDir       string
	MaxUploadBytes  int64
	CORSOrigins     []string
	IndexerEnabled  bool
	IndexerInterval time.Duration
	WebDir          string
	WebEnabled      bool

	// RedisAddr 为空时使用进程内限流；配置后多实例共享限流计数。
	RedisAddr     string
	RedisPassword string
	RedisDB       int

	BootstrapTeacher  string
	BootstrapStudents []string
}

func Load() Config {
	cwd, _ := os.Getwd()

	abiPath := env("CONTRACT_ABI_PATH", "../src/deployment.json")
	// 兼容从仓库根目录启动：backend/ 与 src/ 同级。
	if _, err := os.Stat(abiPath); err != nil {
		alt := filepath.Join(cwd, "src", "deployment.json")
		if _, statErr := os.Stat(alt); statErr == nil {
			abiPath = alt
		}
	}

	return Config{
		Env:               env("APP_ENV", "dev"),
		HTTPPort:          env("HTTP_PORT", "8080"),
		DatabaseDSN:       env("DATABASE_URL", "./data/chainproof.db"),
		ChainRPCURL:       env("CHAIN_RPC_URL", "http://127.0.0.1:8545"),
		ChainID:           envInt64("CHAIN_ID", 31337),
		ContractAddress:   env("CONTRACT_ADDRESS", ""),
		ContractABIPath:   abiPath,
		JWTSecret:         env("JWT_SECRET", "dev-secret-change-me"),
		JWTExpiry:         envDuration("JWT_EXPIRY", 2*time.Hour),
		UploadDir:         env("UPLOAD_DIR", "./data/uploads"),
		MaxUploadBytes:    envInt64("MAX_UPLOAD_MB", 50) * 1024 * 1024,
		CORSOrigins:       splitCSV(env("CORS_ORIGINS", "http://127.0.0.1:5173")),
		IndexerEnabled:    envBool("INDEXER_ENABLED", true),
		IndexerInterval:   envDuration("INDEXER_INTERVAL", 3*time.Second),
		WebDir:            env("WEB_DIR", "../dist"),
		WebEnabled:        envBool("WEB_ENABLED", true),
		RedisAddr:         env("REDIS_ADDR", ""),
		RedisPassword:     env("REDIS_PASSWORD", ""),
		RedisDB:           int(envInt64("REDIS_DB", 0)),
		BootstrapTeacher:  env("BOOTSTRAP_TEACHER_ADDRESS", ""),
		BootstrapStudents: splitCSV(env("BOOTSTRAP_STUDENT_ADDRESSES", "")),
	}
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
