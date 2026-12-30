package reviews

import (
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
	FileName      = "reviews.json"

	DirectionDown = "down"

	VerdictConsistent    = "consistent"
	VerdictPartial       = "partial"
	VerdictContradictory = "contradictory"
	VerdictInsufficient  = "insufficient"

	ClaimSupported    = "supported"
	ClaimContradicted = "contradicted"
	ClaimInsufficient = "insufficient"

	ReviewerAI    = "ai"
	ReviewerHuman = "human"
)

var verdicts = map[string]bool{
	VerdictConsistent:    true,
	VerdictPartial:       true,
	VerdictContradictory: true,
	VerdictInsufficient:  true,
}

var claimStatuses = map[string]bool{
	ClaimSupported:    true,
	ClaimContradicted: true,
	ClaimInsufficient: true,
}

var reviewerTypes = map[string]bool{
	ReviewerAI:    true,
	ReviewerHuman: true,
}

type Reviewer struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type Target struct {
	SnippetID string `json:"snippetId"`
	CodeHash  string `json:"codeHash"`
}

type Evidence struct {
	SnippetID string `json:"snippetId"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Quote     string `json:"quote"`
}

type Claim struct {
	Text     string     `json:"text"`
	Status   string     `json:"status"`
	Evidence []Evidence `json:"evidence"`
}

type MissingBehavior struct {
	Text     string     `json:"text"`
	Evidence []Evidence `json:"evidence"`
}

type Review struct {
	ID               string            `json:"id"`
	Direction        string            `json:"direction"`
	LogicID          string            `json:"logicId"`
	LogicHash        string            `json:"logicHash"`
	Targets          []Target          `json:"targets"`
	Reviewer         Reviewer          `json:"reviewer"`
	Claims           []Claim           `json:"claims"`
	MissingBehaviors []MissingBehavior `json:"missingBehaviors"`
	Verdict          string            `json:"verdict"`
	Summary          string            `json:"summary,omitempty"`
	CreatedAt        string            `json:"createdAt"`
}

type Document struct {
	SchemaVersion int      `json:"schemaVersion"`
	Reviews       []Review `json:"reviews"`
}

type EvidenceInput struct {
	SnippetID string `json:"snippetId"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
}

type ClaimInput struct {
	Text     string          `json:"text"`
	Status   string          `json:"status"`
	Evidence []EvidenceInput `json:"evidence"`
}

type MissingBehaviorInput struct {
	Text     string          `json:"text"`
	Evidence []EvidenceInput `json:"evidence"`
}

type Input struct {
	Direction        string                 `json:"direction,omitempty"`
	LogicID          string                 `json:"logicId"`
	LogicHash        string                 `json:"logicHash"`
	Targets          []Target               `json:"targets"`
	Reviewer         Reviewer               `json:"reviewer"`
	Claims           []ClaimInput           `json:"claims"`
	MissingBehaviors []MissingBehaviorInput `json:"missingBehaviors"`
	Verdict          string                 `json:"verdict,omitempty"`
	Summary          string                 `json:"summary,omitempty"`
}

func StorePath(root string) string {
	return filepath.Join(root, StoreDir, FileName)
}

func ComputeVerdict(claims []Claim, missing []MissingBehavior) string {
	if len(claims) == 0 {
		return VerdictInsufficient
	}
	hasInsufficient := false
	for _, claim := range claims {
		switch claim.Status {
		case ClaimContradicted:
			return VerdictContradictory
		case ClaimInsufficient:
			hasInsufficient = true
		}
	}
	if hasInsufficient {
		return VerdictInsufficient
	}
	if len(missing) > 0 {
		return VerdictPartial
	}
	return VerdictConsistent
}

func validateDocument(doc *Document) error {
	if doc.SchemaVersion != SchemaVersion {
		return fmt.Errorf("不支持的语义评审库版本：%d（需要 %d）", doc.SchemaVersion, SchemaVersion)
	}
	if doc.Reviews == nil {
		return errors.New("reviews 必须是数组")
	}
	seen := make(map[string]bool, len(doc.Reviews))
	for _, review := range doc.Reviews {
		if review.ID == "" {
			return errors.New("评审 id 不能为空")
		}
		if seen[review.ID] {
			return fmt.Errorf("评审 id 重复：%s", review.ID)
		}
		seen[review.ID] = true
		if err := validateReview(review); err != nil {
			return fmt.Errorf("评审 %s 无效：%w", review.ID, err)
		}
	}
	return nil
}

func validateReview(review Review) error {
	if review.Direction != DirectionDown {
		return fmt.Errorf("direction 只能是 %s：%s", DirectionDown, review.Direction)
	}
	if strings.TrimSpace(review.LogicID) == "" {
		return errors.New("logicId 不能为空")
	}
	if !isSHA256(review.LogicHash) {
		return errors.New("logicHash 必须是 64 位 SHA-256")
	}
	if len(review.Targets) == 0 {
		return errors.New("targets 不能为空")
	}
	targetIDs := make(map[string]bool, len(review.Targets))
	for _, target := range review.Targets {
		if strings.TrimSpace(target.SnippetID) == "" {
			return errors.New("targets.snippetId 不能为空")
		}
		if targetIDs[target.SnippetID] {
			return fmt.Errorf("targets 重复：%s", target.SnippetID)
		}
		targetIDs[target.SnippetID] = true
		if !isSHA256(target.CodeHash) {
			return fmt.Errorf("target %s 的 codeHash 必须是 64 位 SHA-256", target.SnippetID)
		}
	}
	if !reviewerTypes[review.Reviewer.Type] {
		return fmt.Errorf("reviewer.type 只能是 ai 或 human：%s", review.Reviewer.Type)
	}
	if strings.TrimSpace(review.Reviewer.Name) == "" {
		return errors.New("reviewer.name 不能为空")
	}
	if utf8.RuneCountInString(review.Reviewer.Name) > 200 {
		return errors.New("reviewer.name 太长（最多 200 字符）")
	}
	if len(review.Claims) == 0 {
		return errors.New("claims 至少需要一条")
	}
	for i, claim := range review.Claims {
		if strings.TrimSpace(claim.Text) == "" {
			return fmt.Errorf("claims[%d].text 不能为空", i)
		}
		if !claimStatuses[claim.Status] {
			return fmt.Errorf("claims[%d].status 不合法：%s", i, claim.Status)
		}
		if claim.Status != ClaimInsufficient && len(claim.Evidence) == 0 {
			return fmt.Errorf("claims[%d] 为 %s 时必须提供证据", i, claim.Status)
		}
		if err := validateEvidence(claim.Evidence, targetIDs); err != nil {
			return fmt.Errorf("claims[%d]：%w", i, err)
		}
	}
	for i, missing := range review.MissingBehaviors {
		if strings.TrimSpace(missing.Text) == "" {
			return fmt.Errorf("missingBehaviors[%d].text 不能为空", i)
		}
		if len(missing.Evidence) == 0 {
			return fmt.Errorf("missingBehaviors[%d] 必须提供证据", i)
		}
		if err := validateEvidence(missing.Evidence, targetIDs); err != nil {
			return fmt.Errorf("missingBehaviors[%d]：%w", i, err)
		}
	}
	expected := ComputeVerdict(review.Claims, review.MissingBehaviors)
	if !verdicts[review.Verdict] || review.Verdict != expected {
		return fmt.Errorf("verdict=%s 与逐条结论不一致，应为 %s", review.Verdict, expected)
	}
	if utf8.RuneCountInString(review.Summary) > 20000 {
		return errors.New("summary 太长（最多 20000 字符）")
	}
	if _, err := time.Parse(time.RFC3339Nano, review.CreatedAt); err != nil {
		return fmt.Errorf("createdAt 不合法：%w", err)
	}
	return nil
}

func validateEvidence(evidence []Evidence, targetIDs map[string]bool) error {
	for i, item := range evidence {
		if !targetIDs[item.SnippetID] {
			return fmt.Errorf("evidence[%d].snippetId 不在 targets 中：%s", i, item.SnippetID)
		}
		if item.StartLine < 1 || item.EndLine < item.StartLine {
			return fmt.Errorf("evidence[%d] 行范围不合法：%d-%d", i, item.StartLine, item.EndLine)
		}
		if strings.TrimSpace(item.Quote) == "" {
			return fmt.Errorf("evidence[%d].quote 不能为空", i)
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

// LogicHash 允许调用方复用 annotations 包的内容哈希定义。
func LogicHash(logic annotations.Annotation) string {
	return annotations.ContentHash(logic)
}
