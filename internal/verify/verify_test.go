package verify

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
)

const verifySampleCode = "package order\n\nfunc validate(amount int) bool {\n\treturn amount > 0\n}\n"

func testGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func writeVerifyFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commitAll(t *testing.T, root, message string) string {
	t.Helper()
	testGit(t, root, "add", "-A")
	testGit(t, root, "commit", "-q", "-m", message)
	return testGit(t, root, "rev-parse", "HEAD")
}

func addVerifyReview(t *testing.T, root, logicID string, partial bool) reviews.Review {
	t.Helper()
	prompt, err := reviews.BuildPrompt(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	snippet := prompt.Snippets[0]
	evidence := []reviews.EvidenceInput{{
		SnippetID: snippet.SnippetID, StartLine: snippet.StartLine + 1, EndLine: snippet.StartLine + 1,
	}}
	input := reviews.Input{
		Direction: prompt.Direction,
		LogicID:   prompt.Logic.ID,
		LogicHash: prompt.Logic.LogicHash,
		Reviewer:  reviews.Reviewer{Type: reviews.ReviewerAI, Name: "verify-test"},
		Claims: []reviews.ClaimInput{{
			Text: "金额大于零时返回 true。", Status: reviews.ClaimSupported, Evidence: evidence,
		}},
	}
	targets := make([]reviews.Target, 0, len(prompt.Snippets))
	for _, item := range prompt.Snippets {
		targets = append(targets, reviews.Target{SnippetID: item.SnippetID, CodeHash: item.CodeHash})
	}
	input.Targets = targets
	if partial {
		input.MissingBehaviors = []reviews.MissingBehaviorInput{{
			Text: "描述没有说明金额小于等于零时返回 false。", Evidence: evidence,
		}}
	}
	review, err := reviews.Add(root, input)
	if err != nil {
		t.Fatal(err)
	}
	return review
}

func setupVerifyRepo(t *testing.T) (root, base, logicID string) {
	t.Helper()
	root = t.TempDir()
	testGit(t, root, "init", "-q")
	testGit(t, root, "config", "user.name", "Dieci Test")
	testGit(t, root, "config", "user.email", "dieci@example.invalid")
	testGit(t, root, "config", "commit.gpgsign", "false")
	testGit(t, root, "config", "core.autocrlf", "false")
	writeVerifyFile(t, root, "src/order.go", verifySampleCode)
	logic, err := annotations.Add(root, annotations.AddInput{
		Title: "校验订单金额", Statement: "读取金额；金额大于零时返回 true，否则返回 false。",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logic.ID}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	addVerifyReview(t, root, logic.ID, false)
	base = commitAll(t, root, "base")
	return root, base, logic.ID
}

func TestVerifyPassesAfterSnippetAndReviewUpdate(t *testing.T) {
	root, base, logicID := setupVerifyRepo(t)
	writeVerifyFile(t, root, "src/order.go", "package order\n\nfunc validate(amount int) bool {\n\treturn amount >= 0\n}\n")
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logicID}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	addVerifyReview(t, root, logicID, false)
	commitAll(t, root, "update code and review")

	result, err := Run(root, base, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.ChangedFiles != 1 || result.ChangedLines != 1 ||
		result.AffectedLogics != 1 || len(result.Violations) != 0 {
		t.Fatalf("expected passing verification: %#v", result)
	}
}

func TestVerifyRejectsUnrecordedChange(t *testing.T) {
	root, base, _ := setupVerifyRepo(t)
	writeVerifyFile(t, root, "src/order.go", "package order\n\nfunc validate(amount int) bool {\n\treturn amount >= 0\n}\n")
	commitAll(t, root, "change without recording")

	result, err := Run(root, base, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if result.OK {
		t.Fatalf("unrecorded change passed: %#v", result)
	}
	conditions := violationConditions(result)
	if !conditions[ConditionChangedLinesUncovered] ||
		!conditions[ConditionAffectedNoSnippet] ||
		!conditions[ConditionReviewStale] {
		t.Fatalf("missing expected violations: %#v", result)
	}
}

func TestVerifyRequiresReviewForNewLogic(t *testing.T) {
	root, base, _ := setupVerifyRepo(t)
	writeVerifyFile(t, root, "src/order.go", verifySampleCode+"func double(x int) int {\n\treturn x * 2\n}\n")
	logic, err := annotations.Add(root, annotations.AddInput{
		Title: "把数字乘以二", Statement: "接收一个整数，返回它乘以二的结果。",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logic.ID}, FilePath: "src/order.go", StartLine: 6, EndLine: 8,
	}); err != nil {
		t.Fatal(err)
	}
	commitAll(t, root, "add logic without review")

	result, err := Run(root, base, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if result.OK {
		t.Fatalf("unreviewed new logic passed: %#v", result)
	}
	conditions := violationConditions(result)
	if conditions[ConditionChangedLinesUncovered] || conditions[ConditionAffectedNoSnippet] {
		t.Fatalf("unexpected non-review violation: %#v", result)
	}
	if !conditions[ConditionReviewMissing] {
		t.Fatalf("expected missing review violation: %#v", result)
	}
}

func TestVerifyCanRejectPartialReview(t *testing.T) {
	root, base, logicID := setupVerifyRepo(t)
	writeVerifyFile(t, root, "src/order.go", "package order\n\nfunc validate(amount int) bool {\n\treturn amount >= 0\n}\n")
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logicID}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	addVerifyReview(t, root, logicID, true)
	commitAll(t, root, "partial review")

	result, err := Run(root, base, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Fatalf("default config should allow partial review: %#v", result)
	}
	config := DefaultConfig()
	config.AllowPartialReview = false
	result, err = Run(root, base, config)
	if err != nil {
		t.Fatal(err)
	}
	if result.OK || !violationConditions(result)[ConditionReviewNotAccepted] {
		t.Fatalf("partial review should be rejected when configured: %#v", result)
	}
}

func TestVerifyExcludesDocumentation(t *testing.T) {
	root, base, _ := setupVerifyRepo(t)
	writeVerifyFile(t, root, "README.md", "documentation change\n")
	commitAll(t, root, "docs")
	result, err := Run(root, base, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.ChangedFiles != 0 || result.ChangedLines != 0 {
		t.Fatalf("documentation should be excluded: %#v", result)
	}
}

func TestVerifyRejectsInvalidBase(t *testing.T) {
	root, _, _ := setupVerifyRepo(t)
	if _, err := Run(root, "not-a-real-base", DefaultConfig()); err == nil {
		t.Fatal("invalid base accepted")
	}
}

func TestConfigPatternsAndLoading(t *testing.T) {
	root := t.TempDir()
	config := DefaultConfig()
	if !config.IsExcluded("README.md") || !config.IsExcluded(".github/workflows/test.yml") ||
		!config.IsExcluded("vendor/foo/bar.go") || config.IsExcluded("internal/app.go") {
		t.Fatalf("default exclusions unexpected: %#v", config)
	}
	path := filepath.Join(root, "verify.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"exclude":["*.md"],"requireReview":false,"allowPartialReview":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(root, path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.RequireReview || loaded.AllowPartialReview || !loaded.IsExcluded("docs/a.md") ||
		loaded.IsExcluded("src/a.go") {
		t.Fatalf("loaded config unexpected: %#v", loaded)
	}
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"unknown":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(root, path); err == nil {
		t.Fatal("unknown config field accepted")
	}
}

func violationConditions(result Result) map[string]bool {
	conditions := make(map[string]bool, len(result.Violations))
	for _, violation := range result.Violations {
		conditions[violation.Condition] = true
	}
	return conditions
}
