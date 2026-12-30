package reviews

import (
	"fmt"
	"strings"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
)

type State struct {
	Review
	Valid   bool     `json:"valid"`
	Reasons []string `json:"reasons,omitempty"`
}

// ListStates 返回评审记录及其当前有效性。评审目标只包含当前仍然新鲜的关联片段。
func ListStates(root, logicID string) ([]State, error) {
	doc, err := Load(root)
	if err != nil {
		return nil, err
	}
	if len(doc.Reviews) == 0 {
		return []State{}, nil
	}
	annotationDoc, err := annotations.Load(root)
	if err != nil {
		return nil, fmt.Errorf("语义评审库存在但代码逻辑库不可读：%w", err)
	}
	snippetDoc, err := snippets.Load(root)
	if err != nil {
		return nil, fmt.Errorf("语义评审库存在但代码片段库不可读：%w", err)
	}
	logicByID := make(map[string]annotations.Annotation, len(annotationDoc.Annotations))
	for _, logic := range annotationDoc.Annotations {
		logicByID[logic.ID] = logic
	}
	snippetByID := make(map[string]snippets.Snippet, len(snippetDoc.Snippets))
	for _, snippet := range snippetDoc.Snippets {
		snippetByID[snippet.ID] = snippet
	}
	freshByLogic := make(map[string]map[string]snippets.Snippet)
	for _, check := range snippets.CheckSnippets(root, snippetDoc.Snippets) {
		if check.Status != snippets.CheckFresh {
			continue
		}
		snippet, ok := snippetByID[check.SnippetID]
		if !ok {
			continue
		}
		for _, link := range snippet.Logics {
			if freshByLogic[link.LogicID] == nil {
				freshByLogic[link.LogicID] = make(map[string]snippets.Snippet)
			}
			freshByLogic[link.LogicID][snippet.ID] = snippet
		}
	}
	states := make([]State, 0, len(doc.Reviews))
	for _, review := range doc.Reviews {
		if logicID != "" && review.LogicID != logicID {
			continue
		}
		state := State{Review: review, Valid: true}
		logic, ok := logicByID[review.LogicID]
		if !ok {
			state.Valid = false
			state.Reasons = append(state.Reasons, "代码逻辑不存在")
		} else {
			if logic.Kind != "logic" {
				state.Valid = false
				state.Reasons = append(state.Reasons, "评审对象不再是代码逻辑")
			}
			if logic.Status != "active" {
				state.Valid = false
				state.Reasons = append(state.Reasons, "代码逻辑不是 active 状态")
			}
			if LogicHash(logic) != review.LogicHash {
				state.Valid = false
				state.Reasons = append(state.Reasons, "代码逻辑描述已变化")
			}
		}
		current := freshByLogic[review.LogicID]
		targets := make(map[string]Target, len(review.Targets))
		for _, target := range review.Targets {
			targets[target.SnippetID] = target
		}
		for _, target := range review.Targets {
			currentSnippet, exists := current[target.SnippetID]
			if !exists {
				state.Valid = false
				if _, stillExists := snippetByID[target.SnippetID]; !stillExists {
					state.Reasons = append(state.Reasons, fmt.Sprintf("目标代码片段不存在：%s", target.SnippetID))
				} else {
					state.Reasons = append(state.Reasons, fmt.Sprintf("目标代码片段已过期或不再关联当前代码逻辑：%s", target.SnippetID))
				}
				continue
			}
			if currentSnippet.CodeHash != target.CodeHash {
				state.Valid = false
				state.Reasons = append(state.Reasons, fmt.Sprintf("目标代码片段内容哈希不一致：%s", target.SnippetID))
			}
		}
		for id := range current {
			if _, exists := targets[id]; !exists {
				state.Valid = false
				state.Reasons = append(state.Reasons, fmt.Sprintf("有当前可用的代码片段未参与评审：%s", id))
			}
		}
		if state.Valid {
			state.Reasons = nil
		} else {
			state.Reasons = uniqueStrings(state.Reasons)
		}
		states = append(states, state)
	}
	return states, nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}
