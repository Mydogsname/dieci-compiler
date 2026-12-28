package annotations

import (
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
	SchemaVersion = 2
	StoreDir      = ".dieci"
	StoreFileName = "annotations.json"
)

var ErrNotInitialized = errors.New("尚未初始化注释库，请先运行 dieci init")

var kinds = []string{
	"goal", "module", "requirement", "constraint",
	"scenario", "acceptance", "decision", "note", "feature",
}

var kindLabels = map[string]string{
	"goal":        "目标",
	"module":      "模块",
	"requirement": "需求",
	"constraint":  "约束",
	"scenario":    "场景",
	"acceptance":  "验收",
	"decision":    "决策",
	"note":        "说明",
	"feature":     "功能",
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
	ParentID  string `json:"parentId,omitempty"`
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
	ParentID  string `json:"parentId"`
}

func StorePath(root string) string {
	return filepath.Join(root, StoreDir, StoreFileName)
}

func KindNames() []string {
	out := append([]string(nil), kinds...)
	return out
}

func IsKind(value string) bool {
	for _, kind := range kinds {
		if kind == value {
			return true
		}
	}
	return false
}

func IsFeature(kind string) bool { return kind == "feature" }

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
	input.ParentID = strings.TrimSpace(input.ParentID)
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
	if doc.SchemaVersion != 1 && doc.SchemaVersion != SchemaVersion {
		return fmt.Errorf("不支持的注释库版本：%d（需要 1 或 %d）", doc.SchemaVersion, SchemaVersion)
	}
	if doc.Annotations == nil {
		return errors.New("annotations 必须是数组")
	}
	byID := make(map[string]Annotation, len(doc.Annotations))
	for _, annotation := range doc.Annotations {
		if annotation.ID == "" {
			return errors.New("注释 id 不能为空")
		}
		if _, exists := byID[annotation.ID]; exists {
			return fmt.Errorf("注释 id 重复：%s", annotation.ID)
		}
		if !IsKind(annotation.Kind) {
			return fmt.Errorf("注释 %s 的 kind 不合法：%s", annotation.ID, annotation.Kind)
		}
		if strings.TrimSpace(annotation.Title) == "" {
			return fmt.Errorf("注释 %s 的 title 为空", annotation.ID)
		}
		if strings.TrimSpace(annotation.Statement) == "" {
			return fmt.Errorf("注释 %s 的 statement 为空", annotation.ID)
		}
		if !statuses[annotation.Status] {
			return fmt.Errorf("注释 %s 的 status 不合法：%s", annotation.ID, annotation.Status)
		}
		if annotation.CreatedAt == "" || annotation.UpdatedAt == "" {
			return fmt.Errorf("注释 %s 缺少时间字段", annotation.ID)
		}
		if _, err := time.Parse(time.RFC3339Nano, annotation.CreatedAt); err != nil {
			return fmt.Errorf("注释 %s 的 createdAt 不是 RFC3339 时间：%w", annotation.ID, err)
		}
		if _, err := time.Parse(time.RFC3339Nano, annotation.UpdatedAt); err != nil {
			return fmt.Errorf("注释 %s 的 updatedAt 不是 RFC3339 时间：%w", annotation.ID, err)
		}
		byID[annotation.ID] = annotation
	}
	for _, annotation := range doc.Annotations {
		if annotation.ParentID == "" {
			if IsFeature(annotation.Kind) {
				return fmt.Errorf("功能说明 %s 必须有父注释，不能是顶层注释", annotation.ID)
			}
			continue
		}
		if annotation.ParentID == annotation.ID {
			return fmt.Errorf("注释 %s 不能以自己为父注释", annotation.ID)
		}
		if _, exists := byID[annotation.ParentID]; !exists {
			return fmt.Errorf("注释 %s 的父注释不存在：%s", annotation.ID, annotation.ParentID)
		}
		if !IsFeature(annotation.Kind) && IsFeature(byID[annotation.ParentID].Kind) {
			return fmt.Errorf("业务注释 %s 不能挂在功能说明 %s 下面", annotation.ID, annotation.ParentID)
		}
	}
	// 父子关系必须无环。
	state := make(map[string]int, len(doc.Annotations))
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("注释层级存在循环：%s", id)
		case 2:
			return nil
		}
		state[id] = 1
		if parent := byID[id].ParentID; parent != "" {
			if err := visit(parent); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for _, annotation := range doc.Annotations {
		if err := visit(annotation.ID); err != nil {
			return err
		}
	}
	for _, annotation := range doc.Annotations {
		if !IsFeature(annotation.Kind) {
			continue
		}
		seen := map[string]bool{}
		cursor := annotation.ParentID
		foundBusiness := false
		for cursor != "" {
			if seen[cursor] {
				return fmt.Errorf("功能说明 %s 的父注释链存在循环", annotation.ID)
			}
			seen[cursor] = true
			parent, exists := byID[cursor]
			if !exists {
				return fmt.Errorf("功能说明 %s 的父注释不存在：%s", annotation.ID, cursor)
			}
			if !IsFeature(parent.Kind) {
				foundBusiness = true
				break
			}
			cursor = parent.ParentID
		}
		if !foundBusiness {
			return fmt.Errorf("功能说明 %s 的父注释链必须通向业务注释", annotation.ID)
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
