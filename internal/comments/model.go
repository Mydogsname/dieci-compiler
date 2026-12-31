package comments

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
)

const (
	SchemaVersion = 1
	StoreDir      = ".dieci"
	FileName      = "comments.json"
	MaxTextLength = 20000
)

var ErrNotInitialized = errors.New("尚未初始化注释库，请先运行 dieci init")

// Annotation 是挂在一条 kind=logic 代码逻辑上的注释。
type Annotation struct {
	ID        string `json:"id"`
	LogicID   string `json:"logicId"`
	Text      string `json:"text"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type Document struct {
	SchemaVersion int          `json:"schemaVersion"`
	Comments      []Annotation `json:"comments"`
}

type CreateInput struct {
	LogicID string `json:"logicId"`
	Text    string `json:"text"`
}

func StorePath(root string) string {
	return filepath.Join(root, StoreDir, FileName)
}

// ContentHash 标识一条注释的内容版本，用于绑定向上评审和判断失效。
func ContentHash(comment Annotation) string {
	sum := sha256.Sum256([]byte("comment-v1\x00" + comment.ID + "\x00" + comment.Text))
	return hex.EncodeToString(sum[:])
}

func validateText(text string) error {
	if utf8.RuneCountInString(text) > MaxTextLength {
		return fmt.Errorf("text 太长（最多 %d 字符）", MaxTextLength)
	}
	return nil
}

func validateDocument(doc *Document, logics map[string]annotations.Annotation) error {
	if doc.SchemaVersion != SchemaVersion {
		return fmt.Errorf("不支持的注释库版本：%d（需要 %d）", doc.SchemaVersion, SchemaVersion)
	}
	if doc.Comments == nil {
		return errors.New("comments 必须是数组")
	}
	seen := make(map[string]bool, len(doc.Comments))
	for _, comment := range doc.Comments {
		if comment.ID == "" {
			return errors.New("注释 id 不能为空")
		}
		if seen[comment.ID] {
			return fmt.Errorf("注释 id 重复：%s", comment.ID)
		}
		seen[comment.ID] = true
		logicID := strings.TrimSpace(comment.LogicID)
		if logicID == "" {
			return fmt.Errorf("注释 %s 的 logicId 不能为空", comment.ID)
		}
		logic, ok := logics[logicID]
		if !ok {
			return fmt.Errorf("注释 %s 指向的代码逻辑不存在：%s", comment.ID, logicID)
		}
		if !annotations.IsLogic(logic.Kind) {
			return fmt.Errorf("注释 %s 只能指向 kind=logic 的代码逻辑：%s 是 %s", comment.ID, logic.ID, logic.Kind)
		}
		if err := validateText(comment.Text); err != nil {
			return fmt.Errorf("注释 %s 无效：%w", comment.ID, err)
		}
		if _, err := time.Parse(time.RFC3339Nano, comment.CreatedAt); err != nil {
			return fmt.Errorf("注释 %s 的 createdAt 不是 RFC3339 时间：%w", comment.ID, err)
		}
		if _, err := time.Parse(time.RFC3339Nano, comment.UpdatedAt); err != nil {
			return fmt.Errorf("注释 %s 的 updatedAt 不是 RFC3339 时间：%w", comment.ID, err)
		}
	}
	return nil
}
