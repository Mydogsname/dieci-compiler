package snippets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
)

const sampleCode = "package order\n\nfunc validate(amount int) bool {\n\treturn amount > 0\n}\n"

type project struct {
	root        string
	goalID      string
	requirement string
	feature     string
}

func setupProject(t *testing.T) project {
	t.Helper()
	root := t.TempDir()
	goal, err := annotations.Add(root, annotations.AddInput{
		Kind: "goal", Title: "订单", Statement: "订单金额必须有效。",
	})
	if err != nil {
		t.Fatal(err)
	}
	requirement, err := annotations.Add(root, annotations.AddInput{
		Kind: "requirement", Title: "下单前校验金额", Statement: "金额必须大于零。", ParentID: goal.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	feature, err := annotations.Add(root, annotations.AddInput{
		Kind: "feature", Title: "校验订单金额", Statement: "金额不大于零时返回失败。", ParentID: requirement.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, root, "src/order.go", sampleCode)
	return project{root: root, goalID: goal.ID, requirement: requirement.ID, feature: feature.ID}
}

func writeProjectFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func addFeature(t *testing.T, root, parent, title string) string {
	t.Helper()
	feature, err := annotations.Add(root, annotations.AddInput{
		Kind: "feature", Title: title, Statement: "这段代码的一项功能。", ParentID: parent,
	})
	if err != nil {
		t.Fatal(err)
	}
	return feature.ID
}

func TestRecordStoresRealSnippetAndMergesFeatures(t *testing.T) {
	p := setupProject(t)
	otherFeature := addFeature(t, p.root, p.requirement, "拒绝无效金额")

	first, err := Record(p.root, Input{
		FeatureIDs: []string{p.feature}, FilePath: "src/order.go",
		StartLine: 3, EndLine: 5, Relation: "implements",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Created || !strings.HasPrefix(first.Snippet.ID, "snip-") ||
		first.Snippet.FilePath != "src/order.go" || first.Snippet.Language != "go" ||
		first.Snippet.StartLine != 3 || first.Snippet.EndLine != 5 {
		t.Fatalf("unexpected snippet: %#v", first)
	}
	const expectedCode = "func validate(amount int) bool {\n\treturn amount > 0\n}"
	if first.Snippet.CodeText != expectedCode {
		t.Fatalf("codeText = %q", first.Snippet.CodeText)
	}
	sum := sha256.Sum256([]byte(expectedCode))
	if first.Snippet.CodeHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("unexpected hash: %s", first.Snippet.CodeHash)
	}
	if _, err := time.Parse(time.RFC3339Nano, first.Snippet.CapturedAt); err != nil {
		t.Fatalf("capturedAt invalid: %v", err)
	}
	if len(first.AddedFeatures) != 1 || first.AddedFeatures[0].AnnotationID != p.feature ||
		first.AddedFeatures[0].Relation != "implements" {
		t.Fatalf("unexpected links: %#v", first.AddedFeatures)
	}
	if _, err := time.Parse(time.RFC3339Nano, first.AddedFeatures[0].CreatedAt); err != nil {
		t.Fatalf("link createdAt invalid: %v", err)
	}

	repeat, err := Record(p.root, Input{
		FeatureIDs: []string{p.feature}, FilePath: "src/order.go",
		StartLine: 3, EndLine: 5, Relation: "implements",
	})
	if err != nil {
		t.Fatal(err)
	}
	if repeat.Created || repeat.Snippet.ID != first.Snippet.ID ||
		len(repeat.AddedFeatures) != 0 || repeat.Skipped != 1 ||
		repeat.Snippet.CapturedAt != first.Snippet.CapturedAt {
		t.Fatalf("repeat should be idempotent: %#v", repeat)
	}

	second, err := Record(p.root, Input{
		FeatureIDs: []string{otherFeature}, FilePath: "src/order.go",
		StartLine: 3, EndLine: 5, Relation: "tests",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Created || second.Snippet.ID != first.Snippet.ID ||
		len(second.AddedFeatures) != 1 || second.AddedFeatures[0].Relation != "tests" ||
		len(second.Snippet.Features) != 2 {
		t.Fatalf("second feature should reuse and extend the snippet: %#v", second)
	}

	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Snippets) != 1 || len(doc.Snippets[0].Features) != 2 {
		t.Fatalf("unexpected store: %#v", doc)
	}
}

func TestRecordAllowsNestedFeatureAndMultipleFeatures(t *testing.T) {
	p := setupProject(t)
	nested := addFeature(t, p.root, p.feature, "只接受正数")
	secondRoot := addFeature(t, p.root, p.requirement, "检查输入")
	result, err := Record(p.root, Input{
		FeatureIDs: []string{nested, secondRoot}, FilePath: "src/order.go",
		StartLine: 4, EndLine: 4, Relation: "supports",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.AddedFeatures) != 2 || len(result.Snippet.Features) != 2 {
		t.Fatalf("expected two feature links: %#v", result)
	}
	if result.Snippet.CodeText != "\treturn amount > 0" {
		t.Fatalf("unexpected single line: %q", result.Snippet.CodeText)
	}
	loaded, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Snippets) != 1 {
		t.Fatalf("expected one snippet, got %d", len(loaded.Snippets))
	}
}

func TestRecordRejectsInvalidInputWithoutWriting(t *testing.T) {
	p := setupProject(t)
	writeProjectFile(t, p.root, "src/blank.txt", "x\n   \n")
	if err := os.WriteFile(filepath.Join(p.root, "src", "binary.dat"), []byte{0, 1, 2, 0xff}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.root, "src", "invalid.txt"), []byte{0xff, 0xfe, 0xfd}, 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(StorePath(p.root))
	if err == nil {
		t.Fatalf("snippet store unexpectedly exists before record: %s", before)
	}
	if !os.IsNotExist(err) {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		input Input
		want  string
	}{
		{"missing feature", Input{FilePath: "src/order.go", StartLine: 1, EndLine: 1}, "至少需要一个 --feature"},
		{"business annotation", Input{FeatureIDs: []string{p.requirement}, FilePath: "src/order.go", StartLine: 1, EndLine: 1}, "kind=feature"},
		{"missing annotation", Input{FeatureIDs: []string{"ann-missing"}, FilePath: "src/order.go", StartLine: 1, EndLine: 1}, "功能说明不存在"},
		{"duplicate feature", Input{FeatureIDs: []string{p.feature, p.feature}, FilePath: "src/order.go", StartLine: 1, EndLine: 1}, "重复的 --feature"},
		{"bad relation", Input{FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 1, EndLine: 1, Relation: "owns"}, "relation 只能是"},
		{"absolute path", Input{FeatureIDs: []string{p.feature}, FilePath: filepath.Join(p.root, "src", "order.go"), StartLine: 1, EndLine: 1}, "必须是工作区相对路径"},
		{"parent path", Input{FeatureIDs: []string{p.feature}, FilePath: "../outside.go", StartLine: 1, EndLine: 1}, "路径不合法"},
		{"store path", Input{FeatureIDs: []string{p.feature}, FilePath: ".dieci/annotations.json", StartLine: 1, EndLine: 1}, "内部文件"},
		{"missing file", Input{FeatureIDs: []string{p.feature}, FilePath: "src/missing.go", StartLine: 1, EndLine: 1}, "文件不存在"},
		{"directory", Input{FeatureIDs: []string{p.feature}, FilePath: "src", StartLine: 1, EndLine: 1}, "不是普通文件"},
		{"default range", Input{FeatureIDs: []string{p.feature}, FilePath: "src/order.go"}, "行范围不合法"},
		{"reversed range", Input{FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 4, EndLine: 3}, "行范围不合法"},
		{"range beyond file", Input{FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 1, EndLine: 99}, "行范围超出文件"},
		{"blank fragment", Input{FeatureIDs: []string{p.feature}, FilePath: "src/blank.txt", StartLine: 2, EndLine: 2}, "代码片段为空"},
		{"binary", Input{FeatureIDs: []string{p.feature}, FilePath: "src/binary.dat", StartLine: 1, EndLine: 1}, "不是可读取的文本代码"},
		{"invalid utf8", Input{FeatureIDs: []string{p.feature}, FilePath: "src/invalid.txt", StartLine: 1, EndLine: 1}, "不是可读取的文本代码"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Record(p.root, tc.input)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want contains %q", err, tc.want)
			}
		})
	}
	if _, err := os.Stat(StorePath(p.root)); !os.IsNotExist(err) {
		t.Fatalf("failed records must not create snippet store: %v", err)
	}
}

func TestChangedCodeCreatesNewSnapshotAndKeepsOld(t *testing.T) {
	p := setupProject(t)
	first, err := Record(p.root, Input{
		FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	changed := "package order\n\nfunc validate(amount int) bool {\n\treturn amount >= 0\n}\n"
	writeProjectFile(t, p.root, "src/order.go", changed)
	second, err := Record(p.root, Input{
		FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !second.Created || second.Snippet.ID == first.Snippet.ID {
		t.Fatalf("changed code must create a new snapshot: first=%s second=%#v", first.Snippet.ID, second)
	}
	if second.Snippet.CodeHash == first.Snippet.CodeHash || second.Snippet.CodeText == first.Snippet.CodeText {
		t.Fatal("new snapshot should hold the changed code")
	}
	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Snippets) != 2 {
		t.Fatalf("expected two snapshots, got %d", len(doc.Snippets))
	}
	byID := map[string]Snippet{}
	for _, snippet := range doc.Snippets {
		byID[snippet.ID] = snippet
	}
	if byID[first.Snippet.ID].CodeText != first.Snippet.CodeText ||
		!strings.Contains(byID[first.Snippet.ID].CodeText, "amount > 0") {
		t.Fatalf("old snapshot lost: %#v", byID[first.Snippet.ID])
	}
}

func TestCorruptSnippetStoreIsNotOverwritten(t *testing.T) {
	p := setupProject(t)
	path := StorePath(p.root)
	broken := []byte("{ this is not json\n")
	if err := os.WriteFile(path, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(p.root, Input{
		FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err == nil {
		t.Fatal("record accepted a corrupt store")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(broken) {
		t.Fatal("corrupt snippet store was overwritten")
	}
	if _, err := Load(p.root); err == nil {
		t.Fatal("Load accepted a corrupt store")
	}
}

func TestLoadRejectsSnippetWithoutFeature(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	doc.Snippets[0].Features = []FeatureLink{}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(StorePath(p.root), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p.root); err == nil || !strings.Contains(err.Error(), "至少关联") {
		t.Fatalf("expected missing-feature error, got %v", err)
	}
}

func TestLoadRejectsSnippetLinkedToBusinessAnnotation(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	doc.Snippets[0].Features[0].AnnotationID = p.requirement
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(StorePath(p.root), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p.root); err == nil || !strings.Contains(err.Error(), "kind=feature") {
		t.Fatalf("expected non-feature error, got %v", err)
	}
}

func TestLoadRejectsHashMismatch(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		FeatureIDs: []string{p.feature}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	doc.Snippets[0].CodeText += "\n// 被改过"
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(StorePath(p.root), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p.root); err == nil || !strings.Contains(err.Error(), "codeHash 与代码原文不匹配") {
		t.Fatalf("expected hash mismatch error, got %v", err)
	}
}

func TestAppendRejectsNonFeatureReference(t *testing.T) {
	p := setupProject(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	sum := sha256.Sum256([]byte("line 1"))
	base := Snippet{
		FilePath: "src/order.go", Language: "go", StartLine: 1, EndLine: 1,
		CodeText: "line 1", CodeHash: hex.EncodeToString(sum[:]), CapturedAt: now,
		Features: []FeatureLink{{AnnotationID: p.requirement, Relation: "implements", CreatedAt: now}},
	}
	if _, _, _, _, err := Append(p.root, base); err == nil || !strings.Contains(err.Error(), "kind=feature") {
		t.Fatalf("business annotation was accepted: %v", err)
	}
	base.Features[0].AnnotationID = "ann-missing"
	if _, _, _, _, err := Append(p.root, base); err == nil || !strings.Contains(err.Error(), "功能说明不存在") {
		t.Fatalf("missing feature was accepted: %v", err)
	}
	if _, err := os.Stat(StorePath(p.root)); !os.IsNotExist(err) {
		t.Fatalf("invalid append must not create store: %v", err)
	}
}

func TestConcurrentRecordKeepsAllSnippets(t *testing.T) {
	p := setupProject(t)
	const workers = 8
	var content strings.Builder
	features := make([]string, workers)
	for i := 0; i < workers; i++ {
		fmt.Fprintf(&content, "line %d\n", i+1)
		features[i] = addFeature(t, p.root, p.requirement, fmt.Sprintf("功能 %d", i+1))
	}
	writeProjectFile(t, p.root, "src/lines.txt", content.String())

	var wait sync.WaitGroup
	errorsOut := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			if _, err := Record(p.root, Input{
				FeatureIDs: []string{features[i]}, FilePath: "src/lines.txt",
				StartLine: i + 1, EndLine: i + 1, Relation: "implements",
			}); err != nil {
				errorsOut <- err
			}
		}(i)
	}
	wait.Wait()
	close(errorsOut)
	for err := range errorsOut {
		t.Errorf("concurrent record failed: %v", err)
	}
	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Snippets) != workers {
		t.Fatalf("lost snippets: got %d, want %d", len(doc.Snippets), workers)
	}
	seenIDs := map[string]bool{}
	seenFeatures := map[string]bool{}
	for _, snippet := range doc.Snippets {
		if seenIDs[snippet.ID] {
			t.Fatalf("duplicate snippet ID %s", snippet.ID)
		}
		seenIDs[snippet.ID] = true
		if len(snippet.Features) != 1 {
			t.Fatalf("snippet %s has %d features", snippet.ID, len(snippet.Features))
		}
		seenFeatures[snippet.Features[0].AnnotationID] = true
	}
	if len(seenFeatures) != workers {
		t.Fatalf("lost features: got %d, want %d", len(seenFeatures), workers)
	}
}
