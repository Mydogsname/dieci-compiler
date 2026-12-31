package upreviews

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mydogsname/dieci-compiler/internal/reviews"
)

const (
	SchemaVersion = 1
	StoreDir      = ".dieci"
	FileName      = "up-reviews.json"
	DirectionUp   = "up"
)

var ErrNotInitialized = errors.New("尚未初始化向上评审库，请先运行 dieci init")

// Review 是“注释 ↔ 代码语义”的向上评审记录，不保存逐条断言或证据。
type Review struct {
	ID          string           `json:"id"`
	Direction   string           `json:"direction"`
	LogicID     string           `json:"logicId"`
	LogicHash   string           `json:"logicHash"`
	CommentID   string           `json:"commentId"`
	CommentHash string           `json:"commentHash"`
	Result      string           `json:"result"`
	Reviewer    reviews.Reviewer `json:"reviewer"`
	CreatedAt   string           `json:"createdAt"`
}

type Document struct {
	SchemaVersion int      `json:"schemaVersion"`
	Reviews       []Review `json:"reviews"`
}

type Input struct {
	LogicID   string `json:"logicId"`
	CommentID string `json:"commentId"`
	Result    string `json:"result"`
}

func StorePath(root string) string {
	return filepath.Join(root, StoreDir, FileName)
}

func IsResult(value string) bool {
	switch value {
	case reviews.VerdictConsistent, reviews.VerdictPartial,
		reviews.VerdictContradictory, reviews.VerdictInsufficient:
		return true
	}
	return false
}

func validateDocument(doc *Document) error {
	if doc.SchemaVersion != SchemaVersion {
		return fmt.Errorf("不支持的向上评审库版本：%d（需要 %d）", doc.SchemaVersion, SchemaVersion)
	}
	if doc.Reviews == nil {
		return errors.New("reviews 必须是数组")
	}
	seen := make(map[string]bool, len(doc.Reviews))
	for _, review := range doc.Reviews {
		if review.ID == "" {
			return errors.New("向上评审 id 不能为空")
		}
		if seen[review.ID] {
			return fmt.Errorf("向上评审 id 重复：%s", review.ID)
		}
		seen[review.ID] = true
		if review.Direction != DirectionUp {
			return fmt.Errorf("向上评审 %s 的 direction 只能是 %s：%s", review.ID, DirectionUp, review.Direction)
		}
		if strings.TrimSpace(review.LogicID) == "" {
			return fmt.Errorf("向上评审 %s 的 logicId 不能为空", review.ID)
		}
		if !isSHA256(review.LogicHash) {
			return fmt.Errorf("向上评审 %s 的 logicHash 必须是 64 位 SHA-256", review.ID)
		}
		if strings.TrimSpace(review.CommentID) == "" {
			return fmt.Errorf("向上评审 %s 的 commentId 不能为空", review.ID)
		}
		if !isSHA256(review.CommentHash) {
			return fmt.Errorf("向上评审 %s 的 commentHash 必须是 64 位 SHA-256", review.ID)
		}
		if !IsResult(review.Result) {
			return fmt.Errorf("向上评审 %s 的 result 不合法：%s", review.ID, review.Result)
		}
		if review.Reviewer.Type != reviews.ReviewerAI {
			return fmt.Errorf("向上评审 %s 的 reviewer.type 只能是 %s：%s", review.ID, reviews.ReviewerAI, review.Reviewer.Type)
		}
		if strings.TrimSpace(review.Reviewer.Name) == "" {
			return fmt.Errorf("向上评审 %s 的 reviewer.name 不能为空", review.ID)
		}
		if utf8.RuneCountInString(review.Reviewer.Name) > 200 {
			return fmt.Errorf("向上评审 %s 的 reviewer.name 太长（最多 200 字符）", review.ID)
		}
		if _, err := time.Parse(time.RFC3339Nano, review.CreatedAt); err != nil {
			return fmt.Errorf("向上评审 %s 的 createdAt 不合法：%w", review.ID, err)
		}
	}
	return nil
}

func isSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}
