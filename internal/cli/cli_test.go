package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
)

func run(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, strings.NewReader(stdin), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestCLIInitAddListJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	if code, out, errOut := run(t, "", "init"); code != 0 || !strings.Contains(out, "annotations.json") || errOut != "" {
		t.Fatalf("init failed: %d %q %q", code, out, errOut)
	}
	code, out, errOut := run(t, "",
		"annotate", "add",
		"--kind", "goal", "--title", "目标", "--body", "收集 AI 写的注释", "--json",
	)
	if code != 0 || errOut != "" {
		t.Fatalf("add failed: %d %q %q", code, out, errOut)
	}
	var added addResult
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	if !added.OK || added.Annotation == nil || !strings.HasPrefix(added.Annotation.ID, "ann-") {
		t.Fatalf("unexpected add result: %#v", added)
	}
	id := added.Annotation.ID

	stdin := `{"kind":"requirement","title":"层级注释","statement":"父子关系可读\n第二行","parentId":"` + id + `"}`
	code, out, errOut = run(t, stdin, "annotate", "add", "--from-json", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("from-json add failed: %d %q %q", code, out, errOut)
	}
	var child addResult
	if err := json.Unmarshal([]byte(out), &child); err != nil {
		t.Fatal(err)
	}
	if child.Annotation == nil || child.Annotation.ParentID != id || child.Annotation.Statement != "父子关系可读\n第二行" {
		t.Fatalf("unexpected child: %#v", child)
	}

	code, out, errOut = run(t, "", "annotate", "list", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("list failed: %d %q %q", code, out, errOut)
	}
	var doc annotations.Document
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != annotations.SchemaVersion || len(doc.Annotations) != 2 {
		t.Fatalf("unexpected document: %#v", doc)
	}

	code, out, errOut = run(t, "", "annotate", "list")
	if code != 0 || !strings.Contains(out, "注释树（2 条，代码关系 0 条）") ||
		!strings.Contains(out, "└─ [需求]") || errOut != "" {
		t.Fatalf("human tree unexpected: %d %q %q", code, out, errOut)
	}
}

func TestCLIValidationAndExitCodes(t *testing.T) {
	t.Chdir(t.TempDir())
	if code, _, _ := run(t, "", "init"); code != 0 {
		t.Fatal("init failed")
	}
	if code, _, _ := run(t, "", "annotate", "add", "--kind", "goal", "--title", "已有", "--body", "已有内容"); code != 0 {
		t.Fatal("initial add failed")
	}
	before, err := os.ReadFile(annotations.StorePath("."))
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "", "annotate", "add", "--kind", "bad", "--title", "x", "--body", "y", "--json")
	if code != 1 || !strings.Contains(out, `"ok": false`) || !strings.Contains(errOut, "kind 只能是") {
		t.Fatalf("invalid add unexpected: %d %q %q", code, out, errOut)
	}
	after, err := os.ReadFile(annotations.StorePath("."))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("invalid CLI add modified file")
	}
	if code, _, _ := run(t, "", "annotate", "add", "--from-json", "--title", "x"); code != 1 {
		t.Fatalf("mixed from-json/flags should fail, got %d", code)
	}
	if code, _, _ := run(t, "", "annotate", "unknown"); code != 2 {
		t.Fatalf("unknown subcommand should return 2, got %d", code)
	}
	if code, out, _ := run(t, "", "version"); code != 0 || !strings.Contains(out, Version) {
		t.Fatalf("version failed: %d %q", code, out)
	}
}

func TestCLIListBeforeInitFails(t *testing.T) {
	t.Chdir(t.TempDir())
	code, _, errOut := run(t, "", "annotate", "list")
	if code != 1 || !strings.Contains(errOut, "请先运行 dieci init") {
		t.Fatalf("unexpected: %d %q", code, errOut)
	}
}

func TestCLIRecordAndListCodeLinks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}
	t.Chdir(t.TempDir())
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.name", "Dieci Test")
	runGit("config", "user.email", "dieci@example.invalid")
	runGit("config", "commit.gpgsign", "false")
	runGit("config", "core.autocrlf", "false")
	if err := os.WriteFile(filepath.Join(".", "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-q", "-m", "initial")

	if code, _, errOut := run(t, "", "init"); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	code, out, errOut := run(t, "", "annotate", "add",
		"--kind", "requirement", "--title", "主函数", "--body", "收集主函数代码。", "--json")
	if code != 0 {
		t.Fatalf("add failed: %s", errOut)
	}
	var added addResult
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	id := added.Annotation.ID
	code, out, errOut = run(t, "", "record", "--annotation", id, "--file", "main.go", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("record failed: %d %s %s", code, out, errOut)
	}
	var recorded recordResult
	if err := json.Unmarshal([]byte(out), &recorded); err != nil {
		t.Fatal(err)
	}
	if !recorded.OK || len(recorded.Bindings) != 1 || recorded.Bindings[0].Path != "main.go" ||
		recorded.Bindings[0].AnnotationID != id {
		t.Fatalf("unexpected record result: %#v", recorded)
	}
	code, out, errOut = run(t, "", "annotate", "list")
	if code != 0 || !strings.Contains(out, "代码关系 1 条") ||
		!strings.Contains(out, "↳ main.go @ ") || !strings.Contains(out, "（implements") {
		t.Fatalf("list links missing: %d %q %q", code, out, errOut)
	}
	code, out, errOut = run(t, "", "annotate", "list", "--json")
	if code != 0 {
		t.Fatalf("list json failed: %s", errOut)
	}
	var listed listResult
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Annotations) != 1 || len(listed.Bindings) != 1 || listed.Bindings[0].Path != "main.go" {
		t.Fatalf("unexpected list JSON: %#v", listed)
	}
	if code, out, errOut := run(t, "", "record", "--annotation", id, "--file", "missing.go"); code != 1 ||
		!strings.Contains(errOut, "不是 Git 已跟踪文件") {
		t.Fatalf("missing file unexpected: %d %q %q", code, out, errOut)
	}
}
