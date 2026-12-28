package annotations

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

type CodeLink struct {
	LogicID    string
	Path       string
	Language   string
	StartLine  int
	EndLine    int
	Relation   string
	SnippetID  string
	CapturedAt string
}

func shortTime(value string) string {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}
	return parsed.Local().Format("2006-01-02 15:04")
}

// RenderList 按创建时间显示全部代码逻辑描述。
func RenderList(list []Annotation) string {
	return RenderListWithLinks(list, nil)
}

// RenderListWithLinks 在代码逻辑描述下显示关联的代码片段位置与采集时间。
func RenderListWithLinks(list []Annotation, links []CodeLink) string {
	if len(list) == 0 {
		return "还没有代码逻辑描述。"
	}
	linksByLogic := make(map[string][]CodeLink)
	for _, link := range links {
		linksByLogic[link.LogicID] = append(linksByLogic[link.LogicID], link)
	}
	for id := range linksByLogic {
		sort.Slice(linksByLogic[id], func(i, j int) bool {
			a, b := linksByLogic[id][i], linksByLogic[id][j]
			if a.Path != b.Path {
				return a.Path < b.Path
			}
			if a.StartLine != b.StartLine {
				return a.StartLine < b.StartLine
			}
			if a.EndLine != b.EndLine {
				return a.EndLine < b.EndLine
			}
			return a.Relation < b.Relation
		})
	}
	sorted := append([]Annotation(nil), list...)
	sortForOutput(sorted)
	lines := make([]string, 0, len(sorted)*3)
	for _, annotation := range sorted {
		lines = append(lines, "["+KindLabel(annotation.Kind)+"] "+annotation.ID+" "+annotation.Title+
			"（创建 "+shortTime(annotation.CreatedAt)+"）")
		for _, line := range strings.Split(annotation.Statement, "\n") {
			lines = append(lines, "  "+strings.TrimRight(line, "\r"))
		}
		for _, link := range linksByLogic[annotation.ID] {
			lines = append(lines, fmt.Sprintf("  ↳ %s:%d-%d（%s，%s，采集 %s）",
				link.Path, link.StartLine, link.EndLine,
				link.Language, link.Relation, shortTime(link.CapturedAt)))
		}
	}
	return strings.Join(lines, "\n")
}

// Find returns an annotation by ID.
func Find(list []Annotation, id string) (Annotation, bool) {
	for _, annotation := range list {
		if annotation.ID == id {
			return annotation, true
		}
	}
	return Annotation{}, false
}

// SortedCopy returns annotations sorted by ID.
func SortedCopy(list []Annotation) []Annotation {
	out := append([]Annotation(nil), list...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
