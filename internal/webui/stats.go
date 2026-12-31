package webui

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Mydogsname/dieci-compiler/internal/comments"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
	"github.com/Mydogsname/dieci-compiler/internal/verify"
)

// CommentStat 是一条业务注释的实现字符统计；每次请求实时计算，不写入数据文件。
type CommentStat struct {
	CommentID        string  `json:"commentId"`
	LogicID          string  `json:"logicId"`
	IncludedChars    int     `json:"includedChars"`
	ExclusiveChars   int     `json:"exclusiveChars"`
	CommonChars      int     `json:"commonChars"`
	IncludedPercent  float64 `json:"includedPercent"`
	ExclusivePercent float64 `json:"exclusivePercent"`
}

// charPosition 用“文件 + 行 + 字符位置”唯一标识一个非空白字符。
type charPosition struct {
	file   string
	line   int
	column int
}

// CountNonSpaceRunes 按 Unicode 字符（rune）统计非空白字符；
// unicode.IsSpace 视为空白，中文等一个字算一个字符。
func CountNonSpaceRunes(text string) int {
	count := 0
	for _, r := range text {
		if !unicode.IsSpace(r) {
			count++
		}
	}
	return count
}

// sourceLines 与代码片段检查使用相同的行切分方式：按 \n 分行并去掉末尾的空行元素。
func sourceLines(data []byte) ([]string, error) {
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, errors.New("文件不是可读取的文本代码（二进制或不支持的编码）")
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines, nil
}

// CountWorkspaceChars 统计工作区源码文件的非空白 Unicode 字符总数，不依赖 Git。
// 遍历工作区根目录下普通文本文件；跳过 .git，含 NUL 或非法 UTF-8 的文件跳过，
// 并套用 .dieci/verify.json 的 exclude（文件不存在时用 verify 默认配置）。
func CountWorkspaceChars(root string) (int, error) {
	config, err := verify.LoadConfig(root, "")
	if err != nil {
		return 0, err
	}
	total := 0
	walkErr := filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if config.IsExcluded(rel) {
			return nil
		}
		data, err := os.ReadFile(current)
		if err != nil {
			return nil
		}
		lines, err := sourceLines(data)
		if err != nil {
			return nil
		}
		for _, line := range lines {
			total += CountNonSpaceRunes(line)
		}
		return nil
	})
	if walkErr != nil {
		return 0, walkErr
	}
	return total, nil
}

// linePositions 返回一行中所有非空白字符的位置，列号按行内 rune 顺序（从 0 开始）。
func linePositions(file string, lineNo int, line string) []charPosition {
	var positions []charPosition
	column := 0
	for _, r := range line {
		if !unicode.IsSpace(r) {
			positions = append(positions, charPosition{file: file, line: lineNo, column: column})
		}
		column++
	}
	return positions
}

func percentOf(part, total int) float64 {
	if total <= 0 {
		return 0
	}
	return float64(part) / float64(total) * 100
}

// ComputeCommentStats 计算每条业务注释的覆盖字符、公共字符和独占字符。
//
// 覆盖字符只来自当前 fresh 且 relation=implements 的关联片段，只看片段在
// 当前文件对应行范围内的非空白 Unicode 字符；同一注释的多个片段或重叠区间
// 按“文件 + 行 + 字符位置”并集去重。一个字符被多条业务注释覆盖时对它们而言
// 是公共字符；包含公共 = 该注释覆盖的全部字符，去除公共 = 仅被该注释覆盖的
// 字符，公共 = 两者之差。分母始终是工作区源码的全部非空白字符总数。
func ComputeCommentStats(root string, commentList []comments.Annotation, snippetList []snippets.Snippet, checks []snippets.Check) ([]CommentStat, int, error) {
	total, err := CountWorkspaceChars(root)
	if err != nil {
		return nil, 0, err
	}

	statusBySnippet := make(map[string]snippets.CheckStatus, len(checks))
	for _, check := range checks {
		statusBySnippet[check.SnippetID] = check.Status
	}
	freshImplements := make(map[string][]snippets.Snippet)
	for _, snippet := range snippetList {
		if statusBySnippet[snippet.ID] != snippets.CheckFresh {
			continue
		}
		for _, link := range snippet.Logics {
			if link.Relation != "implements" {
				continue
			}
			freshImplements[link.LogicID] = append(freshImplements[link.LogicID], snippet)
		}
	}

	linesByFile := make(map[string][]string)
	linesFor := func(filePath string) ([]string, bool) {
		if lines, cached := linesByFile[filePath]; cached {
			return lines, lines != nil
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(filePath)))
		if err != nil {
			linesByFile[filePath] = nil
			return nil, false
		}
		lines, err := sourceLines(data)
		if err != nil {
			linesByFile[filePath] = nil
			return nil, false
		}
		linesByFile[filePath] = lines
		return lines, true
	}

	coverage := make([]map[charPosition]struct{}, len(commentList))
	coveredBy := make(map[charPosition]int)
	for index, comment := range commentList {
		positions := make(map[charPosition]struct{})
		for _, snippet := range freshImplements[comment.LogicID] {
			lines, ok := linesFor(snippet.FilePath)
			if !ok || snippet.StartLine < 1 || snippet.EndLine < snippet.StartLine || snippet.EndLine > len(lines) {
				continue
			}
			for lineNo := snippet.StartLine; lineNo <= snippet.EndLine; lineNo++ {
				for _, position := range linePositions(snippet.FilePath, lineNo, lines[lineNo-1]) {
					positions[position] = struct{}{}
				}
			}
		}
		for position := range positions {
			coveredBy[position]++
		}
		coverage[index] = positions
	}

	stats := make([]CommentStat, 0, len(commentList))
	for index, comment := range commentList {
		included := len(coverage[index])
		exclusive := 0
		for position := range coverage[index] {
			if coveredBy[position] == 1 {
				exclusive++
			}
		}
		stats = append(stats, CommentStat{
			CommentID:        comment.ID,
			LogicID:          comment.LogicID,
			IncludedChars:    included,
			ExclusiveChars:   exclusive,
			CommonChars:      included - exclusive,
			IncludedPercent:  percentOf(included, total),
			ExclusivePercent: percentOf(exclusive, total),
		})
	}
	return stats, total, nil
}
