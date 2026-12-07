package config

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

// LoadDotEnv 读取简单的 KEY=VALUE 文件；已存在的环境变量优先，便于本地开发。
// 依次尝试当前目录、同级的 backend/ 与各级父目录，便于从仓库根或 backend 子目录启动。
func LoadDotEnv(path string) {
	candidate, data, ok := readDotEnv(path)
	if !ok {
		return
	}
	log.Printf("config: loaded %s", candidate)

	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		value = strings.Trim(value, `"'`)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		_ = os.Setenv(key, value)
	}
}

func readDotEnv(path string) (string, []byte, bool) {
	for _, candidate := range dotEnvCandidates(path) {
		data, err := os.ReadFile(candidate)
		if err == nil {
			return candidate, data, true
		}
	}
	return "", nil, false
}

func dotEnvCandidates(path string) []string {
	candidates := []string{path}
	if filepath.IsAbs(path) {
		return candidates
	}

	cwd, err := os.Getwd()
	if err != nil {
		return candidates
	}

	for dir := cwd; ; {
		candidates = append(candidates,
			filepath.Join(dir, path),
			filepath.Join(dir, "backend", path),
		)
		parent := filepath.Dir(dir)
		if parent == dir {
			return candidates
		}
		dir = parent
	}
}
