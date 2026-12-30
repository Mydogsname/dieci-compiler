package verify

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
)

const (
	ConditionChangedLinesUncovered = "changed_lines_not_recorded"
	ConditionAffectedNoSnippet     = "affected_logic_without_current_snippet"
	ConditionReviewMissing         = "review_missing"
	ConditionReviewStale           = "review_stale"
	ConditionReviewNotAccepted     = "review_not_accepted"
)

type Violation struct {
	Condition string `json:"condition"`
	Path      string `json:"path,omitempty"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
	LogicID   string `json:"logicId,omitempty"`
	ReviewID  string `json:"reviewId,omitempty"`
	Verdict   string `json:"verdict,omitempty"`
	Message   string `json:"message"`
}

type Result struct {
	OK             bool        `json:"ok"`
	Base           string      `json:"base"`
	BaseCommit     string      `json:"baseCommit"`
	ChangedFiles   int         `json:"changedFiles"`
	ChangedLines   int         `json:"changedLines"`
	ActiveLogics   int         `json:"activeLogics"`
	AffectedLogics int         `json:"affectedLogics"`
	Violations     []Violation `json:"violations"`
}

func Run(root, base string, config Config) (Result, error) {
	if err := requireRepoRoot(root); err != nil {
		return Result{}, err
	}
	baseCommit, err := resolveCommit(root, base)
	if err != nil {
		return Result{}, err
	}
	changes, err := ChangedFiles(root, baseCommit)
	if err != nil {
		return Result{}, err
	}

	annotationDoc, err := annotations.Load(root)
	if err != nil {
		if errors.Is(err, annotations.ErrNotInitialized) {
			return Result{}, errors.New("代码逻辑库尚未初始化，请先 dieci init")
		}
		return Result{}, err
	}
	snippetDoc, err := snippets.Load(root)
	if err != nil {
		return Result{}, err
	}
	reviewStates, err := reviews.ListStates(root, "")
	if err != nil {
		return Result{}, err
	}
	baseAnnotations, err := loadBaseAnnotations(root, baseCommit)
	if err != nil {
		return Result{}, err
	}
	baseSnippets, err := loadBaseSnippets(root, baseCommit)
	if err != nil {
		return Result{}, err
	}

	checks := snippets.CheckSnippets(root, snippetDoc.Snippets)
	freshByFile := make(map[string][]snippets.Snippet)
	freshByLogic := make(map[string][]snippets.Snippet)
	checkByID := make(map[string]snippets.Check, len(checks))
	for _, check := range checks {
		checkByID[check.SnippetID] = check
	}
	for _, snippet := range snippetDoc.Snippets {
		if checkByID[snippet.ID].Status != snippets.CheckFresh {
			continue
		}
		freshByFile[snippet.FilePath] = append(freshByFile[snippet.FilePath], snippet)
		for _, link := range snippet.Logics {
			freshByLogic[link.LogicID] = append(freshByLogic[link.LogicID], snippet)
		}
	}

	result := Result{Base: base, BaseCommit: baseCommit}
	affected := make(map[string]bool)
	for _, logic := range annotationDoc.Annotations {
		if logic.Kind == "logic" && logic.Status == "active" {
			result.ActiveLogics++
		}
	}

	baseLogicByID := make(map[string]annotations.Annotation, len(baseAnnotations))
	for _, logic := range baseAnnotations {
		baseLogicByID[logic.ID] = logic
	}
	baseLinksByLogic := make(map[string][]string)
	for _, snippet := range baseSnippets {
		for _, link := range snippet.Logics {
			baseLinksByLogic[link.LogicID] = append(baseLinksByLogic[link.LogicID], snippet.ID+":"+snippet.CodeHash)
		}
	}
	currentLinksByLogic := make(map[string][]string)
	for _, snippet := range snippetDoc.Snippets {
		for _, link := range snippet.Logics {
			currentLinksByLogic[link.LogicID] = append(currentLinksByLogic[link.LogicID], snippet.ID+":"+snippet.CodeHash)
		}
	}
	for _, logic := range annotationDoc.Annotations {
		if logic.Kind != "logic" || logic.Status != "active" {
			continue
		}
		baseLogic, existed := baseLogicByID[logic.ID]
		if !existed || annotations.ContentHash(baseLogic) != annotations.ContentHash(logic) ||
			!sameStrings(baseLinksByLogic[logic.ID], currentLinksByLogic[logic.ID]) {
			affected[logic.ID] = true
		}
	}

	for _, change := range changes {
		if change.Path != "" && config.IsExcluded(change.Path) {
			continue
		}
		if change.Path == "" && change.OldPath != "" && config.IsExcluded(change.OldPath) {
			continue
		}
		if len(change.DeletedLines) > 0 {
			for _, baseSnippet := range baseSnippetsForPath(baseSnippets, change.OldPath) {
				if rangesOverlap(baseSnippet.StartLine, baseSnippet.EndLine, change.DeletedLines) {
					for _, link := range baseSnippet.Logics {
						affected[link.LogicID] = true
					}
				}
			}
		}
		if len(change.NewLines) == 0 {
			continue
		}
		result.ChangedFiles++
		result.ChangedLines += len(change.NewLines)
		fileSnippets := freshByFile[change.Path]
		var uncovered []int
		for _, line := range change.NewLines {
			lineCovered := false
			for _, snippet := range fileSnippets {
				if line >= snippet.StartLine && line <= snippet.EndLine {
					lineCovered = true
					for _, link := range snippet.Logics {
						affected[link.LogicID] = true
					}
					break
				}
			}
			if !lineCovered {
				uncovered = append(uncovered, line)
			}
		}
		for _, span := range contiguousRanges(uncovered) {
			result.Violations = append(result.Violations, Violation{
				Condition: ConditionChangedLinesUncovered,
				Path:      change.Path,
				StartLine: span[0],
				EndLine:   span[1],
				Message:   fmt.Sprintf("改动的代码行 %d-%d 没有被当前代码片段覆盖", span[0], span[1]),
			})
		}
	}

	latestByLogic := make(map[string]reviews.State)
	for _, state := range reviewStates {
		latestByLogic[state.LogicID] = state
	}
	activeByID := make(map[string]annotations.Annotation)
	for _, logic := range annotationDoc.Annotations {
		if logic.Kind == "logic" && logic.Status == "active" {
			activeByID[logic.ID] = logic
		}
	}
	for logicID := range affected {
		if _, active := activeByID[logicID]; !active {
			continue
		}
		result.AffectedLogics++
		if len(freshByLogic[logicID]) == 0 {
			result.Violations = append(result.Violations, Violation{
				Condition: ConditionAffectedNoSnippet,
				LogicID:   logicID,
				Message:   "受影响的代码逻辑没有当前可用的代码片段",
			})
		}
		if !config.RequireReview {
			continue
		}
		state, exists := latestByLogic[logicID]
		if !exists {
			result.Violations = append(result.Violations, Violation{
				Condition: ConditionReviewMissing,
				LogicID:   logicID,
				Message:   "受影响的代码逻辑还没有语义评审",
			})
			continue
		}
		if !state.Valid {
			result.Violations = append(result.Violations, Violation{
				Condition: ConditionReviewStale,
				LogicID:   logicID,
				ReviewID:  state.ID,
				Verdict:   state.Verdict,
				Message:   "语义评审已过期：" + strings.Join(state.Reasons, "；"),
			})
			continue
		}
		accepted, message := acceptedVerdict(state, config.AllowPartialReview)
		if !accepted {
			result.Violations = append(result.Violations, Violation{
				Condition: ConditionReviewNotAccepted,
				LogicID:   logicID,
				ReviewID:  state.ID,
				Verdict:   state.Verdict,
				Message:   message,
			})
		}
	}
	sort.Slice(result.Violations, func(i, j int) bool {
		a, b := result.Violations[i], result.Violations[j]
		if a.Condition != b.Condition {
			return a.Condition < b.Condition
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.StartLine != b.StartLine {
			return a.StartLine < b.StartLine
		}
		return a.LogicID < b.LogicID
	})
	result.OK = len(result.Violations) == 0
	if result.Violations == nil {
		result.Violations = []Violation{}
	}
	return result, nil
}

func acceptedVerdict(state reviews.State, allowPartial bool) (bool, string) {
	switch state.Verdict {
	case reviews.VerdictConsistent:
		return true, ""
	case reviews.VerdictPartial:
		if allowPartial {
			return true, ""
		}
		return false, "语义评审为部分一致，但当前检查条件要求结论必须是一致"
	case reviews.VerdictContradictory:
		return false, "语义评审结论为有矛盾"
	case reviews.VerdictInsufficient:
		return false, "语义评审结论为证据不足"
	default:
		return false, "语义评审结论不合法：" + state.Verdict
	}
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	left := append([]string(nil), a...)
	right := append([]string(nil), b...)
	sort.Strings(left)
	sort.Strings(right)
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func baseSnippetsForPath(list []snippets.Snippet, path string) []snippets.Snippet {
	var result []snippets.Snippet
	for _, snippet := range list {
		if snippet.FilePath == path {
			result = append(result, snippet)
		}
	}
	return result
}

func rangesOverlap(start, end int, lines []int) bool {
	for _, line := range lines {
		if line >= start && line <= end {
			return true
		}
	}
	return false
}

func contiguousRanges(lines []int) [][2]int {
	if len(lines) == 0 {
		return nil
	}
	var result [][2]int
	start, end := lines[0], lines[0]
	for _, line := range lines[1:] {
		if line == end+1 {
			end = line
			continue
		}
		result = append(result, [2]int{start, end})
		start, end = line, line
	}
	result = append(result, [2]int{start, end})
	return result
}

func loadBaseAnnotations(root, commit string) ([]annotations.Annotation, error) {
	var doc annotations.Document
	found, err := loadGitJSON(root, commit, ".dieci/annotations.json", &doc)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return doc.Annotations, nil
}

func loadBaseSnippets(root, commit string) ([]snippets.Snippet, error) {
	var doc snippets.Document
	found, err := loadGitJSON(root, commit, ".dieci/snippets.json", &doc)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return doc.Snippets, nil
}

func loadGitJSON(root, commit, path string, target any) (bool, error) {
	if _, err := runGit(root, "cat-file", "-e", commit+":"+path); err != nil {
		return false, nil
	}
	output, err := runGit(root, "show", commit+":"+path)
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(output), target); err != nil {
		return false, fmt.Errorf("无法解析基线 %s 的 %s：%w", commit, path, err)
	}
	return true, nil
}
