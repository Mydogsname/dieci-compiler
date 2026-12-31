package webui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/comments"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
)

func writeWorkspaceFile(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func addStatsLogic(t *testing.T, root, title string) annotations.Annotation {
	t.Helper()
	logic, err := annotations.Add(root, annotations.AddInput{
		Title: title, Statement: "读取输入并返回结果。",
	})
	if err != nil {
		t.Fatal(err)
	}
	return logic
}

func addStatsComment(t *testing.T, root, logicID, text string) comments.Annotation {
	t.Helper()
	comment, err := comments.Create(root, comments.CreateInput{LogicID: logicID, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return comment
}

func recordStatsSnippet(t *testing.T, root, logicID, filePath string, startLine, endLine int, relation string) snippets.Snippet {
	t.Helper()
	result, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logicID}, FilePath: filePath,
		StartLine: startLine, EndLine: endLine, Relation: relation,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result.Snippet
}

func commentStatsByID(t *testing.T, stats []CommentStat) map[string]CommentStat {
	t.Helper()
	byID := make(map[string]CommentStat, len(stats))
	for _, stat := range stats {
		byID[stat.CommentID] = stat
	}
	return byID
}

func TestCountNonSpaceRunes(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{"spaces tabs and newlines", " a\tb\nc\r\n", 3},
		{"chinese counts by rune", "中 文\n测试", 4},
		{"unicode spaces are whitespace", "\u00a0a\u3000b\u2003c", 3},
		{"empty", "", 0},
	}
	for _, tc := range cases {
		if got := CountNonSpaceRunes(tc.text); got != tc.want {
			t.Fatalf("%s: CountNonSpaceRunes(%q)=%d want=%d", tc.name, tc.text, got, tc.want)
		}
	}
}

func TestCountWorkspaceCharsHonorsVerifyExcludeAndSkipsNonText(t *testing.T) {
	root := t.TempDir()
	config := map[string]any{
		"schemaVersion":      1,
		"exclude":            []string{".dieci/", "docs/", "assets/", "*.md", "skip.txt"},
		"requireReview":      true,
		"allowPartialReview": true,
	}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	writeWorkspaceFile(t, root, ".dieci/verify.json", raw)
	writeWorkspaceFile(t, root, "src/a.go", []byte("a b\n"))
	writeWorkspaceFile(t, root, "src/zh.txt", []byte("中 文\n"))
	writeWorkspaceFile(t, root, "docs/readme.md", []byte("ignored markdown"))
	writeWorkspaceFile(t, root, "assets/nested/x.go", []byte("ignored asset"))
	writeWorkspaceFile(t, root, "skip.txt", []byte("ignored explicit"))
	writeWorkspaceFile(t, root, "src/binary.dat", []byte{'a', 0, 'b'})
	writeWorkspaceFile(t, root, "src/invalid.txt", []byte{0xff, 0xfe, 'a'})
	writeWorkspaceFile(t, root, ".git/config", []byte("git metadata"))
	writeWorkspaceFile(t, root, ".dieci/annotations.json", []byte(`{"ignored":true}`))

	total, err := CountWorkspaceChars(root)
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 {
		t.Fatalf("workspace chars=%d want=4", total)
	}
}

func TestCountWorkspaceCharsUsesVerifyDefaultsWhenConfigMissing(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFile(t, root, "src/a.go", []byte("ab"))
	writeWorkspaceFile(t, root, "README.md", []byte("ignored markdown"))
	writeWorkspaceFile(t, root, ".dieci/annotations.json", []byte(`{"ignored":true}`))
	writeWorkspaceFile(t, root, "go.mod", []byte("module ignored"))
	writeWorkspaceFile(t, root, "vendor/v.go", []byte("ignored vendor"))
	writeWorkspaceFile(t, root, ".git/HEAD", []byte("ref: refs/heads/main"))

	total, err := CountWorkspaceChars(root)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("workspace chars=%d want=2", total)
	}
}

func TestComputeCommentStatsDedupesOverlappingSnippetsAndFiltersRelation(t *testing.T) {
	root := t.TempDir()
	logic := addStatsLogic(t, root, "订单校验")
	addStatsComment(t, root, logic.ID, "金额必须大于零。")
	writeWorkspaceFile(t, root, "src/code.go", []byte("abcd\nefgh\nij\n"))
	recordStatsSnippet(t, root, logic.ID, "src/code.go", 1, 2, "implements")
	recordStatsSnippet(t, root, logic.ID, "src/code.go", 1, 1, "implements")
	recordStatsSnippet(t, root, logic.ID, "src/code.go", 3, 3, "supports")

	doc, err := snippets.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	commentDoc, err := comments.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	checks := snippets.CheckSnippets(root, doc.Snippets)
	stats, total, err := ComputeCommentStats(root, commentDoc.Comments, doc.Snippets, checks)
	if err != nil {
		t.Fatal(err)
	}
	if total != 10 {
		t.Fatalf("total chars=%d want=10", total)
	}
	if len(stats) != 1 {
		t.Fatalf("stats len=%d want=1", len(stats))
	}
	stat := stats[0]
	if stat.IncludedChars != 8 || stat.ExclusiveChars != 8 || stat.CommonChars != 0 {
		t.Fatalf("overlap dedupe/relation filter failed: %#v", stat)
	}
	if stat.IncludedPercent != 80 || stat.ExclusivePercent != 80 {
		t.Fatalf("unexpected percents: %#v", stat)
	}
}

func TestComputeCommentStatsComputesCommonAndExclusiveAcrossComments(t *testing.T) {
	root := t.TempDir()
	firstLogic := addStatsLogic(t, root, "第一条逻辑")
	secondLogic := addStatsLogic(t, root, "第二条逻辑")
	firstComment := addStatsComment(t, root, firstLogic.ID, "覆盖两行。")
	secondComment := addStatsComment(t, root, secondLogic.ID, "只覆盖第二行。")
	writeWorkspaceFile(t, root, "src/code.go", []byte("abcd\nefgh\n"))
	recordStatsSnippet(t, root, firstLogic.ID, "src/code.go", 1, 2, "implements")
	recordStatsSnippet(t, root, secondLogic.ID, "src/code.go", 2, 2, "implements")

	doc, err := snippets.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	commentDoc, err := comments.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	checks := snippets.CheckSnippets(root, doc.Snippets)
	stats, total, err := ComputeCommentStats(root, commentDoc.Comments, doc.Snippets, checks)
	if err != nil {
		t.Fatal(err)
	}
	if total != 8 {
		t.Fatalf("total chars=%d want=8", total)
	}
	byID := commentStatsByID(t, stats)
	first := byID[firstComment.ID]
	second := byID[secondComment.ID]
	if first.IncludedChars != 8 || first.ExclusiveChars != 4 || first.CommonChars != 4 ||
		first.IncludedPercent != 100 || first.ExclusivePercent != 50 {
		t.Fatalf("unexpected first comment stats: %#v", first)
	}
	if second.IncludedChars != 4 || second.ExclusiveChars != 0 || second.CommonChars != 4 ||
		second.IncludedPercent != 50 || second.ExclusivePercent != 0 {
		t.Fatalf("unexpected second comment stats: %#v", second)
	}
}

func TestComputeCommentStatsCountsCommonByCommentNotLogic(t *testing.T) {
	root := t.TempDir()
	logic := addStatsLogic(t, root, "共享逻辑")
	firstComment := addStatsComment(t, root, logic.ID, "第一条注释。")
	secondComment := addStatsComment(t, root, logic.ID, "第二条注释。")
	writeWorkspaceFile(t, root, "src/code.go", []byte("abcd\n"))
	recordStatsSnippet(t, root, logic.ID, "src/code.go", 1, 1, "implements")

	doc, err := snippets.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	commentDoc, err := comments.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	checks := snippets.CheckSnippets(root, doc.Snippets)
	stats, _, err := ComputeCommentStats(root, commentDoc.Comments, doc.Snippets, checks)
	if err != nil {
		t.Fatal(err)
	}
	byID := commentStatsByID(t, stats)
	for _, id := range []string{firstComment.ID, secondComment.ID} {
		stat := byID[id]
		if stat.IncludedChars != 4 || stat.ExclusiveChars != 0 || stat.CommonChars != 4 {
			t.Fatalf("comments sharing one logic should be common by comment coverage: %s %#v", id, stat)
		}
	}
}

func TestComputeCommentStatsIgnoresMovedAndChangedSnippets(t *testing.T) {
	root := t.TempDir()
	logic := addStatsLogic(t, root, "会移动的代码")
	addStatsComment(t, root, logic.ID, "只统计当前片段。")
	writeWorkspaceFile(t, root, "src/code.go", []byte("abcd\n"))
	recordStatsSnippet(t, root, logic.ID, "src/code.go", 1, 1, "implements")

	// 原片段内容移动到第 2 行，状态为 moved；只计入新采集到第 1 行的 fresh 片段。
	writeWorkspaceFile(t, root, "src/code.go", []byte("ABCD\nabcd\n"))
	recordStatsSnippet(t, root, logic.ID, "src/code.go", 1, 1, "implements")
	doc, err := snippets.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	commentDoc, err := comments.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	checks := snippets.CheckSnippets(root, doc.Snippets)
	statuses := map[string]snippets.CheckStatus{}
	for _, check := range checks {
		statuses[check.SnippetID] = check.Status
	}
	if len(checks) != 2 || statuses[checks[0].SnippetID] != snippets.CheckMoved ||
		statuses[checks[1].SnippetID] != snippets.CheckFresh {
		t.Fatalf("unexpected snippet statuses: %#v", checks)
	}
	stats, total, err := ComputeCommentStats(root, commentDoc.Comments, doc.Snippets, checks)
	if err != nil {
		t.Fatal(err)
	}
	if total != 8 || len(stats) != 1 || stats[0].IncludedChars != 4 ||
		stats[0].ExclusiveChars != 4 || stats[0].CommonChars != 0 {
		t.Fatalf("moved snippet should be excluded: total=%d stats=%#v", total, stats)
	}

	// 新片段也发生变化后，没有任何 fresh implements 片段，覆盖为 0。
	writeWorkspaceFile(t, root, "src/code.go", []byte("xxxx\nabcd\n"))
	doc, err = snippets.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	checks = snippets.CheckSnippets(root, doc.Snippets)
	stats, total, err = ComputeCommentStats(root, commentDoc.Comments, doc.Snippets, checks)
	if err != nil {
		t.Fatal(err)
	}
	if total != 8 || len(stats) != 1 || stats[0].IncludedChars != 0 ||
		stats[0].ExclusiveChars != 0 || stats[0].CommonChars != 0 ||
		stats[0].IncludedPercent != 0 || stats[0].ExclusivePercent != 0 {
		t.Fatalf("stale snippets should be excluded: total=%d stats=%#v", total, stats)
	}
}

func TestNoCommentsFileMeansEmptyListAndZeroStats(t *testing.T) {
	root := t.TempDir()
	addStatsLogic(t, root, "没有注释的逻辑")
	writeWorkspaceFile(t, root, "src/code.go", []byte("abcd\n"))
	if _, err := os.Stat(filepath.Join(root, ".dieci", "comments.json")); !os.IsNotExist(err) {
		t.Fatalf("test setup unexpectedly has comments.json")
	}
	commentDoc, err := comments.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if commentDoc.Comments == nil || len(commentDoc.Comments) != 0 {
		t.Fatalf("missing comments.json should be an empty list: %#v", commentDoc.Comments)
	}
	stats, total, err := ComputeCommentStats(root, commentDoc.Comments, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 0 || total != 4 {
		t.Fatalf("unexpected empty stats: len=%d total=%d", len(stats), total)
	}
}
