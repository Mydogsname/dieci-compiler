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
	root  string
	logic string
}

func setupProject(t *testing.T) project {
	t.Helper()
	root := t.TempDir()
	logic, err := annotations.Add(root, annotations.AddInput{
		Title: "校验订单金额", Statement: "金额大于零时返回 true，否则返回 false。",
	})
	if err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, root, "src/order.go", sampleCode)
	return project{root: root, logic: logic.ID}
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

func addLogic(t *testing.T, root, title string) string {
	t.Helper()
	logic, err := annotations.Add(root, annotations.AddInput{
		Title: title, Statement: "这段代码的一条代码逻辑。",
	})
	if err != nil {
		t.Fatal(err)
	}
	return logic.ID
}

func TestRecordStoresRealSnippetAndMergesLogics(t *testing.T) {
	p := setupProject(t)
	otherLogic := addLogic(t, p.root, "拒绝非正数")

	first, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go",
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
	if len(first.AddedLogics) != 1 || first.AddedLogics[0].LogicID != p.logic ||
		first.AddedLogics[0].Relation != "implements" {
		t.Fatalf("unexpected links: %#v", first.AddedLogics)
	}
	if _, err := time.Parse(time.RFC3339Nano, first.AddedLogics[0].CreatedAt); err != nil {
		t.Fatalf("link createdAt invalid: %v", err)
	}

	repeat, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go",
		StartLine: 3, EndLine: 5, Relation: "implements",
	})
	if err != nil {
		t.Fatal(err)
	}
	if repeat.Created || repeat.Snippet.ID != first.Snippet.ID ||
		len(repeat.AddedLogics) != 0 || repeat.Skipped != 1 ||
		repeat.Snippet.CapturedAt != first.Snippet.CapturedAt {
		t.Fatalf("repeat should be idempotent: %#v", repeat)
	}

	second, err := Record(p.root, Input{
		LogicIDs: []string{otherLogic}, FilePath: "src/order.go",
		StartLine: 3, EndLine: 5, Relation: "tests",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Created || second.Snippet.ID != first.Snippet.ID ||
		len(second.AddedLogics) != 1 || second.AddedLogics[0].Relation != "tests" ||
		len(second.Snippet.Logics) != 2 {
		t.Fatalf("second logic should reuse and extend the snippet: %#v", second)
	}

	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Snippets) != 1 || len(doc.Snippets[0].Logics) != 2 {
		t.Fatalf("unexpected store: %#v", doc)
	}
}

func TestRecordAllowsMultipleLogics(t *testing.T) {
	p := setupProject(t)
	second := addLogic(t, p.root, "判断正数")
	result, err := Record(p.root, Input{
		LogicIDs: []string{p.logic, second}, FilePath: "src/order.go",
		StartLine: 4, EndLine: 4, Relation: "supports",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.AddedLogics) != 2 || len(result.Snippet.Logics) != 2 {
		t.Fatalf("expected two code logic links: %#v", result)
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
		{"missing logic", Input{FilePath: "src/order.go", StartLine: 1, EndLine: 1}, "至少需要一个 --logic"},
		{"missing annotation", Input{LogicIDs: []string{"ann-missing"}, FilePath: "src/order.go", StartLine: 1, EndLine: 1}, "代码逻辑不存在"},
		{"duplicate logic", Input{LogicIDs: []string{p.logic, p.logic}, FilePath: "src/order.go", StartLine: 1, EndLine: 1}, "重复的 --logic"},
		{"bad relation", Input{LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 1, EndLine: 1, Relation: "owns"}, "relation 只能是"},
		{"absolute path", Input{LogicIDs: []string{p.logic}, FilePath: filepath.Join(p.root, "src", "order.go"), StartLine: 1, EndLine: 1}, "必须是工作区相对路径"},
		{"parent path", Input{LogicIDs: []string{p.logic}, FilePath: "../outside.go", StartLine: 1, EndLine: 1}, "路径不合法"},
		{"store path", Input{LogicIDs: []string{p.logic}, FilePath: ".dieci/annotations.json", StartLine: 1, EndLine: 1}, "内部文件"},
		{"missing file", Input{LogicIDs: []string{p.logic}, FilePath: "src/missing.go", StartLine: 1, EndLine: 1}, "文件不存在"},
		{"directory", Input{LogicIDs: []string{p.logic}, FilePath: "src", StartLine: 1, EndLine: 1}, "不是普通文件"},
		{"default range", Input{LogicIDs: []string{p.logic}, FilePath: "src/order.go"}, "行范围不合法"},
		{"reversed range", Input{LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 4, EndLine: 3}, "行范围不合法"},
		{"range beyond file", Input{LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 1, EndLine: 99}, "行范围超出文件"},
		{"blank fragment", Input{LogicIDs: []string{p.logic}, FilePath: "src/blank.txt", StartLine: 2, EndLine: 2}, "代码片段为空"},
		{"binary", Input{LogicIDs: []string{p.logic}, FilePath: "src/binary.dat", StartLine: 1, EndLine: 1}, "不是可读取的文本代码"},
		{"invalid utf8", Input{LogicIDs: []string{p.logic}, FilePath: "src/invalid.txt", StartLine: 1, EndLine: 1}, "不是可读取的文本代码"},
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
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	changed := "package order\n\nfunc validate(amount int) bool {\n\treturn amount >= 0\n}\n"
	writeProjectFile(t, p.root, "src/order.go", changed)
	second, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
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
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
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

func TestLoadRejectsSnippetWithoutLogic(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	doc.Snippets[0].Logics = []LogicLink{}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(StorePath(p.root), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p.root); err == nil || !strings.Contains(err.Error(), "至少关联") {
		t.Fatalf("expected missing-logic error, got %v", err)
	}
}

func TestLoadRejectsUnknownLogicReference(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	doc.Snippets[0].Logics[0].LogicID = "ann-missing"
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(StorePath(p.root), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p.root); err == nil || !strings.Contains(err.Error(), "代码逻辑不存在") {
		t.Fatalf("expected unknown-logic error, got %v", err)
	}
}

func TestLoadRejectsHashMismatch(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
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

func TestAppendRejectsUnknownLogicReference(t *testing.T) {
	p := setupProject(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	sum := sha256.Sum256([]byte("line 1"))
	base := Snippet{
		FilePath: "src/order.go", Language: "go", StartLine: 1, EndLine: 1,
		CodeText: "line 1", CodeHash: hex.EncodeToString(sum[:]), CapturedAt: now,
		Logics: []LogicLink{{LogicID: "ann-missing", Relation: "implements", CreatedAt: now}},
	}
	if _, _, _, _, err := Append(p.root, base); err == nil || !strings.Contains(err.Error(), "代码逻辑不存在") {
		t.Fatalf("missing logic was accepted: %v", err)
	}
	if _, err := os.Stat(StorePath(p.root)); !os.IsNotExist(err) {
		t.Fatalf("invalid append must not create store: %v", err)
	}
}

func TestConcurrentRecordKeepsAllSnippets(t *testing.T) {
	p := setupProject(t)
	const workers = 8
	var content strings.Builder
	logics := make([]string, workers)
	for i := 0; i < workers; i++ {
		fmt.Fprintf(&content, "line %d\n", i+1)
		logics[i] = addLogic(t, p.root, fmt.Sprintf("代码逻辑 %d", i+1))
	}
	writeProjectFile(t, p.root, "src/lines.txt", content.String())

	var wait sync.WaitGroup
	errorsOut := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			if _, err := Record(p.root, Input{
				LogicIDs: []string{logics[i]}, FilePath: "src/lines.txt",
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
	seenLogics := map[string]bool{}
	for _, snippet := range doc.Snippets {
		if seenIDs[snippet.ID] {
			t.Fatalf("duplicate snippet ID %s", snippet.ID)
		}
		seenIDs[snippet.ID] = true
		if len(snippet.Logics) != 1 {
			t.Fatalf("snippet %s has %d logics", snippet.ID, len(snippet.Logics))
		}
		seenLogics[snippet.Logics[0].LogicID] = true
	}
	if len(seenLogics) != workers {
		t.Fatalf("lost logics: got %d, want %d", len(seenLogics), workers)
	}
}
