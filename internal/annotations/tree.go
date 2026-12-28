package annotations

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

type CodeLink struct {
	AnnotationID string
	Path         string
	Language     string
	StartLine    int
	EndLine      int
	Relation     string
	SnippetID    string
	CapturedAt   string
}

func shortTime(value string) string {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}
	return parsed.Local().Format("2006-01-02 15:04")
}

// RenderTree 按父子层级渲染注释；同级按创建时间、再按 ID 排序。
func RenderTree(list []Annotation) string {
	return RenderTreeWithLinks(list, nil)
}

// RenderTreeWithLinks 在注释正文下显示功能说明关联的代码片段位置与采集时间。
func RenderTreeWithLinks(list []Annotation, links []CodeLink) string {
	if len(list) == 0 {
		return "还没有任何注释。"
	}
	linksByAnnotation := make(map[string][]CodeLink)
	for _, link := range links {
		linksByAnnotation[link.AnnotationID] = append(linksByAnnotation[link.AnnotationID], link)
	}
	for id := range linksByAnnotation {
		sort.Slice(linksByAnnotation[id], func(i, j int) bool {
			a, b := linksByAnnotation[id][i], linksByAnnotation[id][j]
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
	children := make(map[string][]Annotation)
	ids := make(map[string]bool, len(sorted))
	for _, annotation := range sorted {
		ids[annotation.ID] = true
	}
	roots := make([]Annotation, 0)
	for _, annotation := range sorted {
		if annotation.ParentID == "" || !ids[annotation.ParentID] {
			roots = append(roots, annotation)
			continue
		}
		children[annotation.ParentID] = append(children[annotation.ParentID], annotation)
	}
	for parent := range children {
		sortForOutput(children[parent])
	}
	lines := []string{}
	visited := make(map[string]bool, len(sorted))
	var render func(annotation Annotation, depth int)
	render = func(annotation Annotation, depth int) {
		if visited[annotation.ID] {
			return
		}
		visited[annotation.ID] = true
		prefix := ""
		if depth > 0 {
			prefix = "└─ "
		}
		lines = append(lines, strings.Repeat("  ", depth)+prefix+
			"["+KindLabel(annotation.Kind)+"] "+annotation.ID+" "+annotation.Title+
			"（创建 "+shortTime(annotation.CreatedAt)+"）")
		for _, line := range strings.Split(annotation.Statement, "\n") {
			lines = append(lines, strings.Repeat("  ", depth+1)+strings.TrimRight(line, "\r"))
		}
		for _, link := range linksByAnnotation[annotation.ID] {
			lines = append(lines, fmt.Sprintf("%s↳ %s:%d-%d（%s，%s，采集 %s）",
				strings.Repeat("  ", depth+1), link.Path, link.StartLine, link.EndLine,
				link.Language, link.Relation, shortTime(link.CapturedAt)))
		}
		for _, child := range children[annotation.ID] {
			render(child, depth+1)
		}
	}
	for _, root := range roots {
		render(root, 0)
	}
	for _, annotation := range sorted {
		if !visited[annotation.ID] {
			render(annotation, 0)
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
