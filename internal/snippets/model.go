package snippets

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const (
	SchemaVersion = 1
	StoreDir      = ".dieci"
	FileName      = "snippets.json"
)

var relations = []string{"implements", "supports", "tests", "references"}

type FeatureLink struct {
	AnnotationID string `json:"annotationId"`
	Relation     string `json:"relation"`
	CreatedAt    string `json:"createdAt"`
}

type Snippet struct {
	ID         string        `json:"id"`
	FilePath   string        `json:"filePath"`
	Language   string        `json:"language"`
	StartLine  int           `json:"startLine"`
	EndLine    int           `json:"endLine"`
	CodeText   string        `json:"codeText"`
	CodeHash   string        `json:"codeHash"`
	CapturedAt string        `json:"capturedAt"`
	Features   []FeatureLink `json:"features"`
}

type Document struct {
	SchemaVersion int       `json:"schemaVersion"`
	Snippets      []Snippet `json:"snippets"`
}

type Input struct {
	FeatureIDs []string
	FilePath   string
	StartLine  int
	EndLine    int
	Relation   string
}

func StorePath(root string) string {
	return filepath.Join(root, StoreDir, FileName)
}

func IsRelation(value string) bool {
	for _, relation := range relations {
		if relation == value {
			return true
		}
	}
	return false
}

func RelationNames() []string {
	return append([]string(nil), relations...)
}

func validateDocument(doc *Document) error {
	if doc.SchemaVersion != SchemaVersion {
		return fmt.Errorf("不支持的代码片段库版本：%d（需要 %d）", doc.SchemaVersion, SchemaVersion)
	}
	if doc.Snippets == nil {
		return errors.New("snippets 必须是数组")
	}
	ids := map[string]bool{}
	for _, snippet := range doc.Snippets {
		if snippet.ID == "" || ids[snippet.ID] {
			return fmt.Errorf("代码片段 id 缺失或重复：%q", snippet.ID)
		}
		ids[snippet.ID] = true
		if err := validateSnippet(snippet); err != nil {
			return fmt.Errorf("代码片段 %s 无效：%w", snippet.ID, err)
		}
	}
	return nil
}

func validateSnippet(snippet Snippet) error {
	if snippet.ID == "" {
		return errors.New("id 不能为空")
	}
	return validateSnippetContent(snippet)
}

// validateSnippetContent 校验调用方提供的采集内容；ID 由存储层生成。
func validateSnippetContent(snippet Snippet) error {
	if snippet.FilePath == "" || filepath.IsAbs(snippet.FilePath) || strings.HasPrefix(snippet.FilePath, "/") {
		return fmt.Errorf("filePath 不合法：%s", snippet.FilePath)
	}
	for _, part := range strings.Split(snippet.FilePath, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("filePath 不合法：%s", snippet.FilePath)
		}
	}
	if snippet.Language == "" {
		return errors.New("language 不能为空")
	}
	if snippet.StartLine < 1 || snippet.EndLine < snippet.StartLine {
		return fmt.Errorf("行范围不合法：%d-%d", snippet.StartLine, snippet.EndLine)
	}
	if strings.TrimSpace(snippet.CodeText) == "" {
		return errors.New("代码原文不能为空")
	}
	if len(snippet.CodeHash) != 64 {
		return errors.New("codeHash 必须是 64 位 SHA-256")
	}
	sum := sha256.Sum256([]byte(snippet.CodeText))
	if snippet.CodeHash != hex.EncodeToString(sum[:]) {
		return errors.New("codeHash 与代码原文不匹配")
	}
	if _, err := time.Parse(time.RFC3339Nano, snippet.CapturedAt); err != nil {
		return fmt.Errorf("capturedAt 不合法：%w", err)
	}
	if len(snippet.Features) == 0 {
		return errors.New("每个代码片段必须至少关联一条功能说明")
	}
	seen := map[string]bool{}
	for _, feature := range snippet.Features {
		if feature.AnnotationID == "" {
			return errors.New("关联的功能说明 ID 不能为空")
		}
		if seen[feature.AnnotationID] {
			return fmt.Errorf("同一代码片段重复关联功能说明：%s", feature.AnnotationID)
		}
		seen[feature.AnnotationID] = true
		if !IsRelation(feature.Relation) {
			return fmt.Errorf("relation 不合法：%s", feature.Relation)
		}
		if _, err := time.Parse(time.RFC3339Nano, feature.CreatedAt); err != nil {
			return fmt.Errorf("关系 createdAt 不合法：%w", err)
		}
	}
	return nil
}
