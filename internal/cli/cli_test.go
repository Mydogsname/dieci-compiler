package cli

import (
	"bytes"
	"encoding/json"
	"os"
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
	if code != 0 || !strings.Contains(out, "注释树（2 条，代码片段 0 个）") ||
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

func TestCLIRecordAndListCodeSnippets(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("src", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("src", "order.go"),
		[]byte("package order\n\nfunc validate(amount int) bool {\n\treturn amount > 0\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code, _, errOut := run(t, "", "init"); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	code, out, errOut := run(t, "", "annotate", "add",
		"--kind", "goal", "--title", "订单", "--body", "订单金额必须有效。", "--json")
	if code != 0 {
		t.Fatalf("add failed: %s", errOut)
	}
	var added addResult
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	goalID := added.Annotation.ID

	code, out, errOut = run(t, "", "annotate", "add",
		"--kind", "requirement", "--title", "下单前校验金额", "--body", "金额必须大于零。",
		"--parent", goalID, "--json")
	if code != 0 {
		t.Fatalf("requirement add failed: %s", errOut)
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	requirementID := added.Annotation.ID

	if code, _, errOut := run(t, "", "annotate", "add",
		"--kind", "feature", "--title", "孤立功能", "--body", "没有父注释", "--json"); code != 1 ||
		!strings.Contains(errOut, "必须指定 --parent") {
		t.Fatalf("feature without parent unexpected: %d %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "annotate", "add",
		"--kind", "note", "--title", "错层业务", "--body", "不能放在功能下面", "--parent", requirementID, "--json"); code != 0 {
		t.Fatalf("note add failed: %d %q", code, errOut)
	}

	code, out, errOut = run(t, "", "annotate", "add",
		"--kind", "feature", "--title", "校验订单金额", "--body", "金额不大于零时返回失败。",
		"--parent", requirementID, "--json")
	if code != 0 {
		t.Fatalf("feature add failed: %s", errOut)
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	featureID := added.Annotation.ID

	if code, _, errOut := run(t, "", "annotate", "add",
		"--kind", "note", "--title", "反向层级", "--body", "业务注释不能挂在功能下面",
		"--parent", featureID, "--json"); code != 1 ||
		!strings.Contains(errOut, "不能挂在功能说明") {
		t.Fatalf("business under feature unexpected: %d %q", code, errOut)
	}

	code, out, errOut = run(t, "", "record", "--feature", featureID,
		"--file", "src/order.go", "--start", "3", "--end", "5", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("record failed: %d %s %s", code, out, errOut)
	}
	var recorded recordResult
	if err := json.Unmarshal([]byte(out), &recorded); err != nil {
		t.Fatal(err)
	}
	if !recorded.OK || !recorded.Created || recorded.Snippet == nil ||
		recorded.Snippet.FilePath != "src/order.go" || recorded.Snippet.Language != "go" ||
		recorded.Snippet.StartLine != 3 || recorded.Snippet.EndLine != 5 ||
		!strings.Contains(recorded.Snippet.CodeText, "func validate") ||
		!strings.Contains(recorded.Snippet.CodeText, "amount > 0") ||
		len(recorded.AddedFeatures) != 1 || recorded.AddedFeatures[0].AnnotationID != featureID {
		t.Fatalf("unexpected record result: %#v", recorded)
	}
	snippetID := recorded.Snippet.ID

	code, out, errOut = run(t, "", "annotate", "list")
	if code != 0 || !strings.Contains(out, "代码片段 1 个") ||
		!strings.Contains(out, "↳ src/order.go:3-5（go，implements，采集 ") ||
		!strings.Contains(out, "（创建 ") {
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
	if len(listed.Annotations) != 4 || len(listed.Snippets) != 1 ||
		listed.Snippets[0].FilePath != "src/order.go" ||
		listed.Snippets[0].ID != snippetID ||
		len(listed.Snippets[0].Features) != 1 ||
		listed.Snippets[0].Features[0].AnnotationID != featureID {
		t.Fatalf("unexpected list JSON: %#v", listed)
	}

	code, out, errOut = run(t, "", "record", "--feature", featureID,
		"--file", "src/order.go", "--start", "3", "--end", "5", "--json")
	if code != 0 {
		t.Fatalf("repeat record failed: %s", errOut)
	}
	recorded = recordResult{}
	if err := json.Unmarshal([]byte(out), &recorded); err != nil {
		t.Fatal(err)
	}
	if recorded.Created || recorded.Snippet == nil || recorded.Snippet.ID != snippetID ||
		len(recorded.AddedFeatures) != 0 || recorded.Skipped != 1 {
		t.Fatalf("repeat record should reuse snippet and skip link: %#v", recorded)
	}

	code, out, errOut = run(t, "", "annotate", "add",
		"--kind", "feature", "--title", "拒绝无效金额", "--body", "说明同一段代码的另一项功能。",
		"--parent", requirementID, "--json")
	if code != 0 {
		t.Fatalf("second feature add failed: %s", errOut)
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, "", "record", "--feature", added.Annotation.ID,
		"--file", "src/order.go", "--start", "3", "--end", "5", "--json")
	if code != 0 {
		t.Fatalf("record second feature failed: %s", errOut)
	}
	recorded = recordResult{}
	if err := json.Unmarshal([]byte(out), &recorded); err != nil {
		t.Fatal(err)
	}
	if recorded.Created || recorded.Snippet == nil || recorded.Snippet.ID != snippetID ||
		len(recorded.Snippet.Features) != 2 || len(recorded.AddedFeatures) != 1 {
		t.Fatalf("adding a second feature should reuse the same snippet: %#v", recorded)
	}

	if code, _, errOut := run(t, "", "record", "--feature", requirementID,
		"--file", "src/order.go", "--start", "3", "--end", "5"); code != 1 ||
		!strings.Contains(errOut, "kind=feature") {
		t.Fatalf("business annotation record unexpected: %d %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "record", "--feature", featureID,
		"--file", "missing.go", "--start", "1", "--end", "1"); code != 1 ||
		!strings.Contains(errOut, "文件不存在") {
		t.Fatalf("missing file unexpected: %d %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "record", "--feature", featureID,
		"--file", "src/order.go", "--start", "1", "--end", "99"); code != 1 ||
		!strings.Contains(errOut, "行范围超出文件") {
		t.Fatalf("out of range unexpected: %d %q", code, errOut)
	}
}
