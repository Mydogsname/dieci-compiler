package bindings

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const (
	SchemaVersion = 1
	StoreDir      = ".dieci"
	FileName      = "bindings.json"
)

var relations = []string{"implements", "supports", "tests", "references"}

type Binding struct {
	ID            string `json:"id"`
	AnnotationID  string `json:"annotationId"`
	CommitSHA     string `json:"commitSha"`
	Path          string `json:"path"`
	Relation      string `json:"relation"`
	ContentSHA256 string `json:"contentSha256"`
	ByteLen       int    `json:"byteLen"`
	LineCount     *int   `json:"lineCount,omitempty"`
	Binary        bool   `json:"binary"`
	CreatedAt     string `json:"createdAt"`
}

type Document struct {
	SchemaVersion int       `json:"schemaVersion"`
	Bindings      []Binding `json:"bindings"`
}

type Input struct {
	AnnotationID  string
	CommitSHA     string
	Path          string
	Relation      string
	ContentSHA256 string
	ByteLen       int
	LineCount     *int
	Binary        bool
}

func StorePath(root string) string {
	return filepath.Join(root, StoreDir, FileName)
}

func RelationNames() []string {
	return append([]string(nil), relations...)
}

func IsRelation(value string) bool {
	for _, relation := range relations {
		if relation == value {
			return true
		}
	}
	return false
}

func isHex(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

func normalizeInput(input Input) (Input, error) {
	input.AnnotationID = strings.TrimSpace(input.AnnotationID)
	input.CommitSHA = strings.TrimSpace(input.CommitSHA)
	input.Path = strings.TrimSpace(strings.ReplaceAll(input.Path, "\\", "/"))
	input.Relation = strings.TrimSpace(input.Relation)
	input.ContentSHA256 = strings.TrimSpace(input.ContentSHA256)
	if input.AnnotationID == "" {
		return input, errors.New("annotationId 不能为空")
	}
	if len(input.CommitSHA) != 40 && len(input.CommitSHA) != 64 || !isHex(input.CommitSHA, len(input.CommitSHA)) {
		return input, fmt.Errorf("commitSha 不合法：%s", input.CommitSHA)
	}
	if input.Path == "" || strings.HasPrefix(input.Path, "/") ||
		(len(input.Path) >= 2 && input.Path[1] == ':' && input.Path[0] != 0) {
		return input, fmt.Errorf("path 不合法：%s", input.Path)
	}
	for _, part := range strings.Split(input.Path, "/") {
		if part == "" || part == "." || part == ".." {
			return input, fmt.Errorf("path 不合法：%s", input.Path)
		}
	}
	for _, r := range input.Path {
		if r < 0x20 || r == 0x7f {
			return input, fmt.Errorf("path 含控制字符：%s", input.Path)
		}
	}
	if !IsRelation(input.Relation) {
		return input, fmt.Errorf("relation 只能是：%s", strings.Join(relations, " / "))
	}
	if !isHex(input.ContentSHA256, 64) {
		return input, errors.New("contentSha256 必须是 64 位十六进制")
	}
	if input.ByteLen < 0 {
		return input, errors.New("byteLen 不能为负数")
	}
	if input.LineCount != nil && *input.LineCount < 0 {
		return input, errors.New("lineCount 不能为负数")
	}
	if input.Binary && input.LineCount != nil {
		return input, errors.New("二进制文件不应带 lineCount")
	}
	if !input.Binary && input.LineCount == nil {
		return input, errors.New("文本文件必须带 lineCount")
	}
	return input, nil
}

func validateDocument(doc *Document) error {
	if doc.SchemaVersion != SchemaVersion {
		return fmt.Errorf("不支持的绑定库版本：%d（需要 %d）", doc.SchemaVersion, SchemaVersion)
	}
	if doc.Bindings == nil {
		return errors.New("bindings 必须是数组")
	}
	ids := map[string]bool{}
	keys := map[string]bool{}
	for _, binding := range doc.Bindings {
		if binding.ID == "" || ids[binding.ID] {
			return fmt.Errorf("绑定 id 缺失或重复：%q", binding.ID)
		}
		ids[binding.ID] = true
		if _, err := normalizeInput(Input{
			AnnotationID: binding.AnnotationID, CommitSHA: binding.CommitSHA,
			Path: binding.Path, Relation: binding.Relation,
			ContentSHA256: binding.ContentSHA256, ByteLen: binding.ByteLen,
			LineCount: binding.LineCount, Binary: binding.Binary,
		}); err != nil {
			return fmt.Errorf("绑定 %s 无效：%w", binding.ID, err)
		}
		key := strings.Join([]string{binding.AnnotationID, binding.CommitSHA, binding.Path, binding.Relation}, "\x00")
		if keys[key] {
			return fmt.Errorf("绑定重复：%s → %s", binding.AnnotationID, binding.Path)
		}
		keys[key] = true
		if _, err := time.Parse(time.RFC3339Nano, binding.CreatedAt); err != nil {
			return fmt.Errorf("绑定 %s 的 createdAt 不合法：%w", binding.ID, err)
		}
	}
	return nil
}
