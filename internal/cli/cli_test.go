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
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/verify"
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
		"--title", "校验订单金额", "--body", "金额不大于零时返回失败。", "--json",
	)
	if code != 0 || errOut != "" {
		t.Fatalf("add failed: %d %q %q", code, out, errOut)
	}
	var added addResult
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	if !added.OK || added.Logic == nil || !strings.HasPrefix(added.Logic.ID, "ann-") ||
		added.Logic.Kind != "logic" {
		t.Fatalf("unexpected add result: %#v", added)
	}

	stdin := `{"title":"返回判断结果","statement":"金额大于零时返回 true，否则返回 false。"}`
	code, out, errOut = run(t, stdin, "annotate", "add", "--from-json", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("from-json add failed: %d %q %q", code, out, errOut)
	}
	var second addResult
	if err := json.Unmarshal([]byte(out), &second); err != nil {
		t.Fatal(err)
	}
	if second.Logic == nil || second.Logic.Kind != "logic" ||
		second.Logic.Statement != "金额大于零时返回 true，否则返回 false。" {
		t.Fatalf("unexpected second logic: %#v", second)
	}

	code, out, errOut = run(t, "", "annotate", "list", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("list failed: %d %q %q", code, out, errOut)
	}
	var listed listResult
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.SchemaVersion != annotations.SchemaVersion || len(listed.Annotations) != 2 || len(listed.Snippets) != 0 {
		t.Fatalf("unexpected document: %#v", listed)
	}
	for _, logic := range listed.Annotations {
		if logic.Kind != "logic" || logic.Title == "" || logic.Statement == "" {
			t.Fatalf("unexpected logic: %#v", logic)
		}
	}

	code, out, errOut = run(t, "", "annotate", "list")
	if code != 0 || !strings.Contains(out, "代码逻辑（2 条，代码片段 0 个）") ||
		!strings.Contains(out, "[代码逻辑]") ||
		strings.Contains(out, "└─") || strings.Contains(out, "功能") || strings.Contains(out, "业务注释") ||
		errOut != "" {
		t.Fatalf("human list unexpected: %d %q %q", code, out, errOut)
	}
}

func TestCLIValidationAndExitCodes(t *testing.T) {
	t.Chdir(t.TempDir())
	if code, _, _ := run(t, "", "init"); code != 0 {
		t.Fatal("init failed")
	}
	if code, _, _ := run(t, "", "annotate", "add", "--title", "已有", "--body", "已有内容"); code != 0 {
		t.Fatal("initial add failed")
	}
	before, err := os.ReadFile(annotations.StorePath("."))
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "", "annotate", "add", "--kind", "goal", "--title", "x", "--body", "y", "--json")
	if code != 1 || !strings.Contains(out, `"ok": false`) || !strings.Contains(errOut, "kind 只能是") {
		t.Fatalf("invalid kind unexpected: %d %q %q", code, out, errOut)
	}
	if code, _, errOut := run(t, "", "annotate", "add", "--kind", "feature", "--title", "x", "--body", "y"); code != 1 ||
		!strings.Contains(errOut, "kind 只能是") {
		t.Fatalf("old feature kind unexpected: %d %q", code, errOut)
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
	if code, _, errOut := run(t, `{"title":"x","statement":"y","parentId":"ann-old"}`, "annotate", "add", "--from-json"); code != 1 ||
		!strings.Contains(errOut, "unknown field") {
		t.Fatalf("obsolete parentId should be rejected: %d %q", code, errOut)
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
		"--kind", "logic", "--title", "校验订单金额", "--body", "金额大于零时返回 true，否则返回 false。", "--json")
	if code != 0 {
		t.Fatalf("add failed: %s", errOut)
	}
	var added addResult
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	logicID := added.Logic.ID

	code, out, errOut = run(t, "", "record", "--logic", logicID,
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
		len(recorded.AddedLogics) != 1 || recorded.AddedLogics[0].LogicID != logicID {
		t.Fatalf("unexpected record result: %#v", recorded)
	}
	if len(recorded.Snippet.Logics) != 1 || recorded.Snippet.Logics[0].LogicID != logicID {
		t.Fatalf("unexpected snippet links: %#v", recorded.Snippet)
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
	if len(listed.Annotations) != 1 || len(listed.Snippets) != 1 ||
		listed.Snippets[0].FilePath != "src/order.go" ||
		listed.Snippets[0].ID != snippetID ||
		len(listed.Snippets[0].Logics) != 1 ||
		listed.Snippets[0].Logics[0].LogicID != logicID {
		t.Fatalf("unexpected list JSON: %#v", listed)
	}

	code, out, errOut = run(t, "", "record", "--logic", logicID,
		"--file", "src/order.go", "--start", "3", "--end", "5", "--json")
	if code != 0 {
		t.Fatalf("repeat record failed: %s", errOut)
	}
	recorded = recordResult{}
	if err := json.Unmarshal([]byte(out), &recorded); err != nil {
		t.Fatal(err)
	}
	if recorded.Created || recorded.Snippet == nil || recorded.Snippet.ID != snippetID ||
		len(recorded.AddedLogics) != 0 || recorded.Skipped != 1 {
		t.Fatalf("repeat record should reuse snippet and skip link: %#v", recorded)
	}

	code, out, errOut = run(t, "", "annotate", "add",
		"--title", "拒绝非正数", "--body", "金额小于等于零时返回 false。", "--json")
	if code != 0 {
		t.Fatalf("second logic add failed: %s", errOut)
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	secondID := added.Logic.ID
	code, out, errOut = run(t, "", "record", "--logic", secondID,
		"--file", "src/order.go", "--start", "3", "--end", "5", "--json")
	if code != 0 {
		t.Fatalf("record second logic failed: %s", errOut)
	}
	recorded = recordResult{}
	if err := json.Unmarshal([]byte(out), &recorded); err != nil {
		t.Fatal(err)
	}
	if recorded.Created || recorded.Snippet == nil || recorded.Snippet.ID != snippetID ||
		len(recorded.Snippet.Logics) != 2 || len(recorded.AddedLogics) != 1 {
		t.Fatalf("adding a second code logic should reuse the same snippet: %#v", recorded)
	}

	if code, _, errOut := run(t, "", "record", "--logic", "ann-missing",
		"--file", "src/order.go", "--start", "3", "--end", "5"); code != 1 ||
		!strings.Contains(errOut, "代码逻辑不存在") {
		t.Fatalf("missing code logic unexpected: %d %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "record", "--logic", logicID,
		"--file", "missing.go", "--start", "1", "--end", "1"); code != 1 ||
		!strings.Contains(errOut, "文件不存在") {
		t.Fatalf("missing file unexpected: %d %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "record", "--logic", logicID,
		"--file", "src/order.go", "--start", "1", "--end", "99"); code != 1 ||
		!strings.Contains(errOut, "行范围超出文件") {
		t.Fatalf("out of range unexpected: %d %q", code, errOut)
	}
}

func TestCLIUpdateLogic(t *testing.T) {
	t.Chdir(t.TempDir())
	if code, _, errOut := run(t, "", "init"); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	code, out, errOut := run(t, "", "annotate", "add",
		"--title", "校验金额", "--body", "金额大于零时返回 true。", "--json")
	if code != 0 {
		t.Fatalf("add failed: %s", errOut)
	}
	var added addResult
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, "", "annotate", "update", "--id", added.Logic.ID,
		"--title", "校验订单金额", "--body", "金额小于等于零时返回 false，否则返回 true。", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("update failed: %d %q %q", code, out, errOut)
	}
	var updated addResult
	if err := json.Unmarshal([]byte(out), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Logic == nil || updated.Logic.ID != added.Logic.ID ||
		updated.Logic.Title != "校验订单金额" ||
		updated.Logic.CreatedAt != added.Logic.CreatedAt ||
		updated.Logic.UpdatedAt == added.Logic.UpdatedAt {
		t.Fatalf("unexpected updated logic: %#v", updated)
	}
	stdin := `{"id":"` + added.Logic.ID + `","title":"拒绝非正数","statement":"金额小于等于零时返回 false。"}`
	code, out, errOut = run(t, stdin, "annotate", "update", "--from-json")
	if code != 0 {
		t.Fatalf("json update failed: %s", errOut)
	}
	if !strings.Contains(out, "代码逻辑已更新") {
		t.Fatalf("unexpected text output: %q", out)
	}
	code, _, errOut = run(t, "", "annotate", "update", "--id", "ann-missing",
		"--title", "x", "--body", "y")
	if code != 1 || !strings.Contains(errOut, "代码逻辑不存在") {
		t.Fatalf("missing update unexpected: %d %q", code, errOut)
	}
}

func TestCLICheckReportsDrift(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("src", 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join("src", "order.go")
	if err := os.WriteFile(target, []byte("package order\n\nfunc validate(x int) bool {\n\treturn x > 0\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "", "init"); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	code, out, errOut := run(t, "", "annotate", "add", "--title", "校验金额", "--body", "金额大于零时返回 true。", "--json")
	if code != 0 {
		t.Fatalf("add failed: %s", errOut)
	}
	var added addResult
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "", "record", "--logic", added.Logic.ID,
		"--file", "src/order.go", "--start", "3", "--end", "5"); code != 0 {
		t.Fatalf("record failed: %s", errOut)
	}

	code, out, errOut = run(t, "", "check", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("fresh check failed: %d %q %q", code, out, errOut)
	}
	var checked checkResult
	if err := json.Unmarshal([]byte(out), &checked); err != nil {
		t.Fatal(err)
	}
	if !checked.OK || checked.Total != 1 || checked.Fresh != 1 || checked.Changed != 0 ||
		checked.GeneratedAt == "" || len(checked.Checks) != 1 {
		t.Fatalf("unexpected fresh check: %#v", checked)
	}

	if err := os.WriteFile(target, []byte("package order\n\nfunc validate(x int) bool {\n\treturn x >= 0\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, "", "check")
	if code != 1 || !strings.Contains(out, "变化 1") || !strings.Contains(out, "[changed]") {
		t.Fatalf("drift text check unexpected: %d %q %q", code, out, errOut)
	}
	code, out, errOut = run(t, "", "check", "--json")
	if code != 1 {
		t.Fatalf("drift json exit = %d, want 1: %q", code, errOut)
	}
	checked = checkResult{}
	if err := json.Unmarshal([]byte(out), &checked); err != nil {
		t.Fatal(err)
	}
	if !checked.OK || checked.Fresh != 0 || checked.Changed != 1 ||
		len(checked.Checks) != 1 || checked.Checks[0].Status != "changed" {
		t.Fatalf("unexpected drift check: %#v", checked)
	}
}

func TestCLIReviewFlow(t *testing.T) {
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
		"--title", "校验订单金额", "--body", "金额大于零时返回 true，否则返回 false。", "--json")
	if code != 0 {
		t.Fatalf("add failed: %s", errOut)
	}
	var added addResult
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "", "record", "--logic", added.Logic.ID,
		"--file", "src/order.go", "--start", "3", "--end", "5"); code != 0 {
		t.Fatalf("record failed: %s", errOut)
	}

	code, out, errOut = run(t, "", "review", "prompt", "--logic", added.Logic.ID)
	if code != 0 || errOut != "" {
		t.Fatalf("prompt failed: %d %q %q", code, out, errOut)
	}
	var promptResult reviewPromptResult
	if err := json.Unmarshal([]byte(out), &promptResult); err != nil {
		t.Fatal(err)
	}
	if !promptResult.OK || promptResult.Prompt == nil || len(promptResult.Prompt.Snippets) != 1 {
		t.Fatalf("unexpected prompt: %#v", promptResult)
	}
	prompt := promptResult.Prompt
	evidenceLine := prompt.Snippets[0].StartLine + 1
	input := reviews.Input{
		Direction: prompt.Direction,
		LogicID:   prompt.Logic.ID,
		LogicHash: prompt.Logic.LogicHash,
		Targets: []reviews.Target{{
			SnippetID: prompt.Snippets[0].SnippetID, CodeHash: prompt.Snippets[0].CodeHash,
		}},
		Reviewer: reviews.Reviewer{Type: reviews.ReviewerAI, Name: "cli-test"},
		Claims: []reviews.ClaimInput{{
			Text: "金额大于零时返回 true。", Status: reviews.ClaimSupported,
			Evidence: []reviews.EvidenceInput{{
				SnippetID: prompt.Snippets[0].SnippetID, StartLine: evidenceLine, EndLine: evidenceLine,
			}},
		}},
	}
	reviewJSON, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, string(reviewJSON), "review", "add", "--from-json", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("review add failed: %d %q %q", code, out, errOut)
	}
	var addedReview reviewAddResult
	if err := json.Unmarshal([]byte(out), &addedReview); err != nil {
		t.Fatal(err)
	}
	if !addedReview.OK || addedReview.Review == nil || addedReview.Review.Verdict != reviews.VerdictConsistent ||
		addedReview.Path != ".dieci/reviews.json" {
		t.Fatalf("unexpected review add result: %#v", addedReview)
	}

	code, out, errOut = run(t, "", "review", "list", "--logic", added.Logic.ID, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("review list failed: %d %q %q", code, out, errOut)
	}
	var listed reviewListResult
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	if !listed.OK || listed.Total != 1 || listed.Valid != 1 || listed.Stale != 0 ||
		len(listed.Reviews) != 1 || !listed.Reviews[0].Valid {
		t.Fatalf("unexpected review list: %#v", listed)
	}

	code, out, errOut = run(t, "", "annotate", "update", "--id", added.Logic.ID,
		"--title", "校验订单金额", "--body", "金额小于等于零时返回 false，否则返回 true。", "--json")
	if code != 0 {
		t.Fatalf("update failed: %s", errOut)
	}
	code, out, errOut = run(t, "", "review", "list", "--logic", added.Logic.ID, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("review list after update failed: %d %q %q", code, out, errOut)
	}
	listed = reviewListResult{}
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Valid != 0 || listed.Stale != 1 || len(listed.Reviews) != 1 ||
		listed.Reviews[0].Valid || !strings.Contains(strings.Join(listed.Reviews[0].Reasons, "；"), "代码逻辑描述已变化") {
		t.Fatalf("update did not stale the review: %#v", listed)
	}
}

func TestCLIVerify(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}
	t.Chdir(t.TempDir())
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("config", "user.name", "Dieci Test")
	git("config", "user.email", "dieci@example.invalid")
	git("config", "commit.gpgsign", "false")
	git("config", "core.autocrlf", "false")
	if code, _, errOut := run(t, "", "init"); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "base")

	code, out, errOut := run(t, "", "verify", "--base", "HEAD", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("clean verify failed: %d %q %q", code, out, errOut)
	}
	var result verify.Result
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.ChangedFiles != 0 || len(result.Violations) != 0 {
		t.Fatalf("unexpected clean verify result: %#v", result)
	}

	if err := os.MkdirAll("src", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("src", "order.go"), []byte("package order\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "unrecorded code")
	code, out, errOut = run(t, "", "verify", "--base", "HEAD~1", "--json")
	if code != 1 {
		t.Fatalf("unrecorded verify exit = %d, want 1: %q", code, errOut)
	}
	result = verify.Result{}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.OK || result.ChangedFiles != 1 || len(result.Violations) == 0 ||
		result.Violations[0].Condition != verify.ConditionChangedLinesUncovered {
		t.Fatalf("unexpected failure result: %#v", result)
	}

	code, out, errOut = run(t, "", "verify", "--base", "not-a-base", "--json")
	if code != 1 || !strings.Contains(out, `"ok": false`) || !strings.Contains(errOut, "基线不是有效提交") {
		t.Fatalf("invalid base unexpected: %d %q %q", code, out, errOut)
	}
}

func TestCLIReviewAPIRejectsInvalidStartupOptions(t *testing.T) {
	t.Chdir(t.TempDir())
	if code, _, errOut := run(t, "", "init"); code != 0 {
		t.Fatalf("init failed: %s", errOut)
	}
	if code, _, errOut := run(t, "", "review", "api", "--addr", "0.0.0.0:4175"); code != 1 ||
		!strings.Contains(errOut, "只能绑定本机回环地址") {
		t.Fatalf("non-loopback API unexpected: %d %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "review", "api", "--addr", "127.0.0.1:0", "--reviewer-name", " "); code != 1 ||
		!strings.Contains(errOut, "--reviewer-name 不能为空") {
		t.Fatalf("empty reviewer unexpected: %d %q", code, errOut)
	}
}
