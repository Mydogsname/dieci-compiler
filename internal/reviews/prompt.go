package reviews

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
)

type PromptLogic struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Statement string `json:"statement"`
	LogicHash string `json:"logicHash"`
}

type PromptSnippet struct {
	SnippetID string `json:"snippetId"`
	FilePath  string `json:"filePath"`
	Language  string `json:"language"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	CodeText  string `json:"codeText"`
	CodeHash  string `json:"codeHash"`
	Relation  string `json:"relation"`
}

type Prompt struct {
	Direction    string          `json:"direction"`
	Logic        PromptLogic     `json:"logic"`
	Snippets     []PromptSnippet `json:"snippets"`
	Instructions []string        `json:"instructions"`
}

// BuildPrompt 生成一次代码逻辑↔代码片段核对所需的完整输入。
// 只使用当前仍然新鲜的关联片段；已过期片段不应继续作为当前代码证据。
func BuildPrompt(root, logicID string) (Prompt, error) {
	logicID = strings.TrimSpace(logicID)
	if logicID == "" {
		return Prompt{}, errors.New("--logic 不能为空")
	}
	annotationDoc, err := annotations.Load(root)
	if err != nil {
		if errors.Is(err, annotations.ErrNotInitialized) {
			return Prompt{}, errors.New("代码逻辑库尚未初始化，请先 dieci init")
		}
		return Prompt{}, err
	}
	logic, ok := annotations.Find(annotationDoc.Annotations, logicID)
	if !ok {
		return Prompt{}, fmt.Errorf("代码逻辑不存在：%s", logicID)
	}
	if !annotations.IsLogic(logic.Kind) {
		return Prompt{}, fmt.Errorf("只能评审 kind=logic 的代码逻辑：%s 是 %s", logic.ID, logic.Kind)
	}
	if logic.Status != "active" {
		return Prompt{}, fmt.Errorf("代码逻辑不是 active 状态：%s（%s）", logic.ID, logic.Status)
	}
	snippetDoc, err := snippets.Load(root)
	if err != nil {
		return Prompt{}, err
	}
	snippetByID := make(map[string]snippets.Snippet, len(snippetDoc.Snippets))
	for _, snippet := range snippetDoc.Snippets {
		snippetByID[snippet.ID] = snippet
	}
	linked := make(map[string]PromptSnippet)
	linkedSnippets := make([]snippets.Snippet, 0)
	for _, snippet := range snippetDoc.Snippets {
		for _, link := range snippet.Logics {
			if link.LogicID != logicID {
				continue
			}
			linkedSnippets = append(linkedSnippets, snippet)
			break
		}
	}
	for _, check := range snippets.CheckSnippets(root, linkedSnippets) {
		if check.Status != snippets.CheckFresh {
			continue
		}
		snippet, ok := snippetByID[check.SnippetID]
		if !ok {
			continue
		}
		relation := ""
		for _, link := range snippet.Logics {
			if link.LogicID == logicID {
				relation = link.Relation
				break
			}
		}
		linked[snippet.ID] = PromptSnippet{
			SnippetID: snippet.ID,
			FilePath:  snippet.FilePath,
			Language:  snippet.Language,
			StartLine: snippet.StartLine,
			EndLine:   snippet.EndLine,
			CodeText:  snippet.CodeText,
			CodeHash:  snippet.CodeHash,
			Relation:  relation,
		}
	}
	if len(linked) == 0 {
		return Prompt{}, errors.New("该代码逻辑没有当前可用的代码片段（未关联或全部已过期），请先重新采集")
	}
	list := make([]PromptSnippet, 0, len(linked))
	for _, snippet := range linked {
		list = append(list, snippet)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].FilePath != list[j].FilePath {
			return list[i].FilePath < list[j].FilePath
		}
		if list[i].StartLine != list[j].StartLine {
			return list[i].StartLine < list[j].StartLine
		}
		return list[i].SnippetID < list[j].SnippetID
	})
	return Prompt{
		Direction: DirectionDown,
		Logic: PromptLogic{
			ID: logic.ID, Title: logic.Title, Statement: logic.Statement, LogicHash: LogicHash(logic),
		},
		Snippets: list,
		Instructions: []string{
			"逐条提取代码逻辑描述中的行为断言，不要只给总体结论。",
			"每条断言 status 只能是 supported、contradicted 或 insufficient；supported/contradicted 至少要有一条证据。",
			"证据 snippetId 必须来自 snippets；startLine/endLine 使用源文件的绝对行号，且落在该片段范围内；quote 由 dieci 截取，不要提交。",
			"代码中做了但描述没写的重要行为写入 missingBehaviors，并给出证据。",
			"reviewer.type 只能是 ai 或 human，reviewer.name 不能为空。",
			"targets 必须包含 snippets 中的全部片段，logicHash 使用 logic.logicHash。",
			"verdict 可以省略；如果填写，必须与工具按 claims 和 missingBehaviors 计算的结果一致。",
		},
	}, nil
}
