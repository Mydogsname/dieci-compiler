package snippets

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

type CheckStatus string

const (
	CheckFresh      CheckStatus = "fresh"
	CheckChanged    CheckStatus = "changed"
	CheckMoved      CheckStatus = "moved"
	CheckMissing    CheckStatus = "missing"
	CheckUnreadable CheckStatus = "unreadable"
)

type Check struct {
	SnippetID        string      `json:"snippetId"`
	FilePath         string      `json:"filePath"`
	Status           CheckStatus `json:"status"`
	CurrentStartLine int         `json:"currentStartLine,omitempty"`
	CurrentEndLine   int         `json:"currentEndLine,omitempty"`
	Message          string      `json:"message,omitempty"`
}

type CheckSummary struct {
	Total      int `json:"total"`
	Fresh      int `json:"fresh"`
	Changed    int `json:"changed"`
	Moved      int `json:"moved"`
	Missing    int `json:"missing"`
	Unreadable int `json:"unreadable"`
}

// CheckAll 检查全部代码片段；只读取工作区，不修改代码片段库。
func CheckAll(root string) ([]Check, error) {
	doc, err := Load(root)
	if err != nil {
		return nil, err
	}
	return CheckSnippets(root, doc.Snippets), nil
}

// CheckSnippets 逐个比较当前文件与已保存的代码片段。
func CheckSnippets(root string, list []Snippet) []Check {
	checks := make([]Check, 0, len(list))
	for _, snippet := range list {
		checks = append(checks, checkSnippet(root, snippet))
	}
	return checks
}

func SummarizeChecks(checks []Check) CheckSummary {
	summary := CheckSummary{Total: len(checks)}
	for _, check := range checks {
		switch check.Status {
		case CheckFresh:
			summary.Fresh++
		case CheckChanged:
			summary.Changed++
		case CheckMoved:
			summary.Moved++
		case CheckMissing:
			summary.Missing++
		case CheckUnreadable:
			summary.Unreadable++
		}
	}
	return summary
}

func checkSnippet(root string, snippet Snippet) Check {
	check := Check{SnippetID: snippet.ID, FilePath: snippet.FilePath}
	abs, _, err := normalizeFilePath(root, snippet.FilePath)
	if err != nil {
		check.Status = CheckUnreadable
		check.Message = err.Error()
		return check
	}
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			check.Status = CheckMissing
			check.Message = "文件不存在"
			return check
		}
		check.Status = CheckUnreadable
		check.Message = fmt.Sprintf("无法读取文件信息：%v", err)
		return check
	}
	if !info.Mode().IsRegular() {
		check.Status = CheckUnreadable
		check.Message = "目标不是普通文件"
		return check
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		check.Status = CheckUnreadable
		check.Message = fmt.Sprintf("读取文件失败：%v", err)
		return check
	}
	lines, err := checkCodeLines(data)
	if err != nil {
		check.Status = CheckUnreadable
		check.Message = err.Error()
		return check
	}
	if snippet.StartLine >= 1 && snippet.EndLine >= snippet.StartLine && snippet.EndLine <= len(lines) {
		current := strings.Join(lines[snippet.StartLine-1:snippet.EndLine], "\n")
		if current == snippet.CodeText {
			check.Status = CheckFresh
			return check
		}
	}
	block := strings.Split(snippet.CodeText, "\n")
	for start := 0; start+len(block) <= len(lines); start++ {
		matches := true
		for offset := range block {
			if lines[start+offset] != block[offset] {
				matches = false
				break
			}
		}
		if matches {
			check.Status = CheckMoved
			check.CurrentStartLine = start + 1
			check.CurrentEndLine = start + len(block)
			check.Message = fmt.Sprintf("相同内容出现在 %d-%d 行", check.CurrentStartLine, check.CurrentEndLine)
			return check
		}
	}
	check.Status = CheckChanged
	check.Message = "当前文件中的代码与原片段不一致"
	return check
}

func checkCodeLines(data []byte) ([]string, error) {
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, errors.New("文件不是可读取的文本代码（二进制或不支持的编码）")
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return nil, errors.New("文件是空的")
	}
	return lines, nil
}
