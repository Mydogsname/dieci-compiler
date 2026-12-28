package annotations

import (
	"fmt"
	"sort"
	"strings"
)

type CodeLink struct {
	AnnotationID string
	Path         string
	CommitSHA    string
	Relation     string
	LineCount    *int
	Binary       bool
	CreatedAt    string
}

// RenderTree 按父子层级渲染注释；同级按创建时间、再按 ID 排序。
func RenderTree(list []Annotation) string {
	return RenderTreeWithLinks(list, nil)
}

// RenderTreeWithLinks 在注释正文下显示注释与 Git 代码引用的关系。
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
			if a.CommitSHA != b.CommitSHA {
				return a.CommitSHA < b.CommitSHA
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
			"["+KindLabel(annotation.Kind)+"] "+annotation.ID+" "+annotation.Title)
		for _, line := range strings.Split(annotation.Statement, "\n") {
			lines = append(lines, strings.Repeat("  ", depth+1)+strings.TrimRight(line, "\r"))
		}
		for _, link := range linksByAnnotation[annotation.ID] {
			shortCommit := link.CommitSHA
			if len(shortCommit) > 7 {
				shortCommit = shortCommit[:7]
			}
			detail := ""
			if link.LineCount != nil {
				detail = fmt.Sprintf("，%d 行", *link.LineCount)
			} else if link.Binary {
				detail = "，二进制"
			}
			lines = append(lines, fmt.Sprintf("%s↳ %s @ %s（%s%s）",
				strings.Repeat("  ", depth+1), link.Path, shortCommit, link.Relation, detail))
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
