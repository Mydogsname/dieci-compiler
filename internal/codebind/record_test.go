package codebind

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/bindings"
)

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}
}

func runGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

type fixture struct {
	root         string
	annotationID string
	mainContent  []byte
	readme       []byte
	binary       []byte
	head         string
}

func setupRepo(t *testing.T) fixture {
	t.Helper()
	requireGit(t)
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	runGit(t, root, "config", "user.name", "Dieci Test")
	runGit(t, root, "config", "user.email", "dieci@example.invalid")
	runGit(t, root, "config", "commit.gpgsign", "false")
	runGit(t, root, "config", "core.autocrlf", "false")
	mainContent := []byte("package main\n\nfunc main() { println(\"hi\") }\n")
	readme := []byte("# Demo\n")
	binary := []byte{0, 1, 2, 0, 255}
	if err := os.WriteFile(filepath.Join(root, "main.go"), mainContent, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), readme, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "binary.bin"), binary, 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "main.go", "README.md", "binary.bin")
	runGit(t, root, "commit", "-q", "-m", "initial")
	head := runGit(t, root, "rev-parse", "HEAD")
	annotation, err := annotations.Add(root, annotations.AddInput{
		Kind: "requirement", Title: "实现功能", Statement: "这段代码实现某个需求。",
	})
	if err != nil {
		t.Fatal(err)
	}
	return fixture{
		root: root, annotationID: annotation.ID,
		mainContent: mainContent, readme: readme, binary: binary, head: head,
	}
}

func TestRecordCommittedFilesAndHistory(t *testing.T) {
	f := setupRepo(t)
	result, err := Record(f.root, f.annotationID, []string{"main.go", "README.md", "binary.bin"}, "implements")
	if err != nil {
		t.Fatal(err)
	}
	if result.CommitSHA != f.head || len(result.Added) != 3 || result.Skipped != 0 {
		t.Fatalf("unexpected result: %#v", result)
	}
	doc, err := bindings.Load(f.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Bindings) != 3 {
		t.Fatalf("expected 3 bindings, got %d", len(doc.Bindings))
	}
	byPath := map[string]bindings.Binding{}
	for _, binding := range doc.Bindings {
		byPath[binding.Path] = binding
	}
	main := byPath["main.go"]
	sum := sha256.Sum256(f.mainContent)
	if main.CommitSHA != f.head || main.AnnotationID != f.annotationID ||
		main.ContentSHA256 != hex.EncodeToString(sum[:]) || main.ByteLen != len(f.mainContent) ||
		main.LineCount == nil || *main.LineCount != 3 || main.Binary ||
		main.Relation != "implements" || !strings.HasPrefix(main.ID, "bind-") {
		t.Fatalf("unexpected main binding: %#v", main)
	}
	bin := byPath["binary.bin"]
	if !bin.Binary || bin.LineCount != nil {
		t.Fatalf("binary fact wrong: %#v", bin)
	}

	dup, err := Record(f.root, f.annotationID, []string{"main.go", "README.md", "binary.bin"}, "implements")
	if err != nil {
		t.Fatal(err)
	}
	if len(dup.Added) != 0 || dup.Skipped != 3 {
		t.Fatalf("duplicate record should be idempotent: %#v", dup)
	}

	changed := []byte("package main\n\nfunc main() { println(\"changed\") }\n")
	if err := os.WriteFile(filepath.Join(f.root, "main.go"), changed, 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, f.root, "add", "main.go")
	runGit(t, f.root, "commit", "-q", "-m", "change")
	second, err := Record(f.root, f.annotationID, []string{"main.go"}, "tests")
	if err != nil {
		t.Fatal(err)
	}
	if second.CommitSHA == f.head || len(second.Added) != 1 || second.Added[0].Relation != "tests" {
		t.Fatalf("unexpected second record: %#v", second)
	}
	doc, _ = bindings.Load(f.root)
	mainHistory := 0
	for _, binding := range doc.Bindings {
		if binding.Path == "main.go" {
			mainHistory++
		}
	}
	if len(doc.Bindings) != 4 || mainHistory != 2 {
		t.Fatalf("history not preserved: %#v", doc.Bindings)
	}
	if byPath["binary.bin"].ID != bin.ID {
		t.Fatal("unexpected binary id change")
	}
	if !bytes.Equal(f.binary, []byte{0, 1, 2, 0, 255}) {
		t.Fatal("binary test data changed")
	}
}

func TestRecordRejectsDirtyUntrackedAndBadPaths(t *testing.T) {
	f := setupRepo(t)
	if err := os.WriteFile(filepath.Join(f.root, "README.md"), []byte("# changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(f.root, f.annotationID, []string{"README.md"}, "implements"); err == nil ||
		!strings.Contains(err.Error(), "有未提交改动") {
		t.Fatalf("expected dirty rejection, got %v", err)
	}
	runGit(t, f.root, "add", "README.md")
	if _, err := Record(f.root, f.annotationID, []string{"README.md"}, "implements"); err == nil ||
		!strings.Contains(err.Error(), "有未提交改动") {
		t.Fatalf("staged modification should also be rejected, got %v", err)
	}
	if err := os.WriteFile(filepath.Join(f.root, "new.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(f.root, f.annotationID, []string{"new.go"}, "implements"); err == nil ||
		!strings.Contains(err.Error(), "不是 Git 已跟踪文件") {
		t.Fatalf("untracked file should be rejected, got %v", err)
	}
	for _, bad := range []string{"../escape.go", "/etc/passwd", "C:/tmp/x.go", "a//b.go"} {
		if _, err := Record(f.root, f.annotationID, []string{bad}, "implements"); err == nil {
			t.Fatalf("bad path accepted: %q", bad)
		}
	}
}

func TestRecordValidationAndCorruptBindings(t *testing.T) {
	f := setupRepo(t)
	if _, err := Record(f.root, "ann-missing", []string{"main.go"}, "implements"); err == nil ||
		!strings.Contains(err.Error(), "注释不存在") {
		t.Fatalf("expected missing annotation error, got %v", err)
	}
	if _, err := Record(f.root, f.annotationID, nil, "implements"); err == nil {
		t.Fatal("empty files accepted")
	}
	if _, err := Record(f.root, f.annotationID, []string{"main.go"}, "bad"); err == nil {
		t.Fatal("bad relation accepted")
	}
	noGit := t.TempDir()
	noGitAnn, err := annotations.Add(noGit, annotations.AddInput{Kind: "note", Title: "x", Statement: "y"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Record(noGit, noGitAnn.ID, []string{"main.go"}, "implements"); err == nil ||
		!strings.Contains(err.Error(), "Git 仓库") {
		t.Fatalf("non-git workspace accepted, got %v", err)
	}

	path := bindings.StorePath(f.root)
	bad := []byte(`{"schemaVersion":1,"bindings":[`)
	if err := os.WriteFile(path, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(f.root, f.annotationID, []string{"main.go"}, "implements"); err == nil ||
		!strings.Contains(err.Error(), "绑定库不是合法 JSON") {
		t.Fatalf("corrupt bindings warning missing: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bad, after) {
		t.Fatal("malformed bindings file was overwritten")
	}
}
