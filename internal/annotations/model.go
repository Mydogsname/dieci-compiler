package annotations

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	SchemaVersion = 3
	StoreDir      = ".dieci"
	StoreFileName = "annotations.json"
)

var ErrNotInitialized = errors.New("尚未初始化代码逻辑库，请先运行 dieci init")

var kinds = []string{"logic"}

var kindLabels = map[string]string{
	"logic": "代码逻辑",
}

var statuses = map[string]bool{
	"draft":    true,
	"active":   true,
	"done":     true,
	"obsolete": true,
}

type Annotation struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Statement string `json:"statement"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type Document struct {
	SchemaVersion int          `json:"schemaVersion"`
	Annotations   []Annotation `json:"annotations"`
}

type AddInput struct {
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Statement string `json:"statement"`
}

func StorePath(root string) string {
	return filepath.Join(root, StoreDir, StoreFileName)
}

func KindNames() []string {
	return append([]string(nil), kinds...)
}

func IsKind(value string) bool {
	for _, kind := range kinds {
		if kind == value {
			return true
		}
	}
	return false
}

func IsLogic(kind string) bool { return kind == "logic" }

// ContentHash 标识代码逻辑描述的内容版本，用于绑定语义评审和判断失效。
func ContentHash(annotation Annotation) string {
	sum := sha256.Sum256([]byte("logic-v1\x00" + annotation.ID + "\x00" +
		annotation.Title + "\x00" + annotation.Statement))
	return hex.EncodeToString(sum[:])
}

func KindLabel(kind string) string {
	if label, ok := kindLabels[kind]; ok {
		return label
	}
	return kind
}

func normalizeInput(input AddInput) (AddInput, error) {
	input.Kind = strings.TrimSpace(input.Kind)
	input.Title = strings.TrimSpace(input.Title)
	input.Statement = strings.TrimSpace(input.Statement)
	if input.Kind == "" {
		input.Kind = "logic"
	}
	if !IsKind(input.Kind) {
		return input, fmt.Errorf("kind 只能是：%s", strings.Join(kinds, " / "))
	}
	if input.Title == "" {
		return input, errors.New("title 不能为空")
	}
	if utf8.RuneCountInString(input.Title) > 160 {
		return input, errors.New("title 太长（最多 160 字符）")
	}
	if input.Statement == "" {
		return input, errors.New("statement 不能为空")
	}
	if utf8.RuneCountInString(input.Statement) > 20000 {
		return input, errors.New("statement 太长（最多 20000 字符）")
	}
	return input, nil
}

func validateDocument(doc *Document) error {
	if doc.SchemaVersion != SchemaVersion {
		return fmt.Errorf("不支持的代码逻辑库版本：%d（需要 %d）", doc.SchemaVersion, SchemaVersion)
	}
	if doc.Annotations == nil {
		return errors.New("annotations 必须是数组")
	}
	seen := make(map[string]bool, len(doc.Annotations))
	for _, annotation := range doc.Annotations {
		if annotation.ID == "" {
			return errors.New("代码逻辑 id 不能为空")
		}
		if seen[annotation.ID] {
			return fmt.Errorf("代码逻辑 id 重复：%s", annotation.ID)
		}
		seen[annotation.ID] = true
		if !IsKind(annotation.Kind) {
			return fmt.Errorf("代码逻辑 %s 的 kind 不合法：%s", annotation.ID, annotation.Kind)
		}
		if strings.TrimSpace(annotation.Title) == "" {
			return fmt.Errorf("代码逻辑 %s 的 title 为空", annotation.ID)
		}
		if strings.TrimSpace(annotation.Statement) == "" {
			return fmt.Errorf("代码逻辑 %s 的 statement 为空", annotation.ID)
		}
		if !statuses[annotation.Status] {
			return fmt.Errorf("代码逻辑 %s 的 status 不合法：%s", annotation.ID, annotation.Status)
		}
		if annotation.CreatedAt == "" || annotation.UpdatedAt == "" {
			return fmt.Errorf("代码逻辑 %s 缺少时间字段", annotation.ID)
		}
		if _, err := time.Parse(time.RFC3339Nano, annotation.CreatedAt); err != nil {
			return fmt.Errorf("代码逻辑 %s 的 createdAt 不是 RFC3339 时间：%w", annotation.ID, err)
		}
		if _, err := time.Parse(time.RFC3339Nano, annotation.UpdatedAt); err != nil {
			return fmt.Errorf("代码逻辑 %s 的 updatedAt 不是 RFC3339 时间：%w", annotation.ID, err)
		}
	}
	return nil
}

func sortForOutput(list []Annotation) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
}

func filepathAbs(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", fmt.Errorf("工作目录不存在：%w", err)
	}
	return abs, nil
}
