package verify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	SchemaVersion     = 1
	DefaultConfigPath = ".dieci/verify.json"
)

type Config struct {
	SchemaVersion      int      `json:"schemaVersion"`
	Exclude            []string `json:"exclude"`
	RequireReview      bool     `json:"requireReview"`
	AllowPartialReview bool     `json:"allowPartialReview"`
}

func DefaultConfig() Config {
	return Config{
		SchemaVersion:      SchemaVersion,
		Exclude:            []string{".dieci/", ".github/", "vendor/", "node_modules/", "*.md", ".gitignore", "go.mod", "go.sum", "LICENSE"},
		RequireReview:      true,
		AllowPartialReview: true,
	}
}

// LoadConfig 在默认值之上读取项目配置；配置文件不存在时使用默认值。
func LoadConfig(root, configPath string) (Config, error) {
	config := DefaultConfig()
	if strings.TrimSpace(configPath) == "" {
		configPath = DefaultConfigPath
	}
	if !filepath.IsAbs(configPath) {
		configPath = filepath.Join(root, filepath.FromSlash(configPath))
	}
	data, err := os.ReadFile(configPath)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return Config{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("合并前检查配置不合法：%w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return Config{}, errors.New("合并前检查配置 JSON 后有多余内容")
	}
	if config.SchemaVersion != SchemaVersion {
		return Config{}, fmt.Errorf("不支持的合并前检查配置版本：%d（需要 %d）", config.SchemaVersion, SchemaVersion)
	}
	return config, nil
}

func (config Config) IsExcluded(rel string) bool {
	rel = filepath.ToSlash(rel)
	for _, pattern := range config.Exclude {
		if matchPattern(rel, pattern) {
			return true
		}
	}
	return false
}

func matchPattern(rel, pattern string) bool {
	pattern = filepath.ToSlash(strings.TrimSpace(pattern))
	if pattern == "" {
		return false
	}
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(rel, pattern)
	}
	if !strings.Contains(pattern, "/") {
		matched, err := path.Match(pattern, path.Base(rel))
		return err == nil && matched
	}
	matched, err := path.Match(pattern, rel)
	return err == nil && matched
}
