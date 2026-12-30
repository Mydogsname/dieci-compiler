package reviews

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
)

const reviewSampleCode = "package order\n\nfunc validate(amount int) bool {\n\treturn amount > 0\n}\n"

func setupReview(t *testing.T) (root, logicID, snippetID string) {
	t.Helper()
	root = t.TempDir()
	logic, err := annotations.Add(root, annotations.AddInput{
		Title: "校验订单金额", Statement: "读取金额；金额大于零时返回 true，否则返回 false。",
	})
	if err != nil {
		t.Fatal(err)
	}
	writeReviewFile(t, root, "src/order.go", reviewSampleCode)
	result, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logic.ID}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	return root, logic.ID, result.Snippet.ID
}

func writeReviewFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func evidenceAt(snippetID string) EvidenceInput {
	return EvidenceInput{SnippetID: snippetID, StartLine: 4, EndLine: 4}
}

func baseReviewInput(t *testing.T, root, logicID, snippetID string) Input {
	t.Helper()
	prompt, err := BuildPrompt(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	return Input{
		Direction: DirectionDown,
		LogicID:   prompt.Logic.ID,
		LogicHash: prompt.Logic.LogicHash,
		Targets: []Target{{
			SnippetID: prompt.Snippets[0].SnippetID, CodeHash: prompt.Snippets[0].CodeHash,
		}},
		Reviewer: Reviewer{Type: ReviewerAI, Name: "test-reviewer"},
		Claims: []ClaimInput{{
			Text: "金额大于零时返回 true。", Status: ClaimSupported,
			Evidence: []EvidenceInput{evidenceAt(snippetID)},
		}},
	}
}

func TestPromptAndConsistentReview(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	prompt, err := BuildPrompt(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	if prompt.Direction != DirectionDown || prompt.Logic.ID != logicID ||
		len(prompt.Logic.LogicHash) != 64 || len(prompt.Snippets) != 1 {
		t.Fatalf("unexpected prompt: %#v", prompt)
	}
	snippet := prompt.Snippets[0]
	if snippet.SnippetID != snippetID || snippet.FilePath != "src/order.go" ||
		snippet.StartLine != 3 || snippet.EndLine != 5 ||
		snippet.Relation != "implements" || !strings.Contains(snippet.CodeText, "amount > 0") ||
		len(snippet.CodeHash) != 64 {
		t.Fatalf("unexpected prompt snippet: %#v", snippet)
	}
	input := baseReviewInput(t, root, logicID, snippetID)
	review, err := Add(root, input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(review.ID, "rev-") || review.Verdict != VerdictConsistent ||
		review.LogicID != logicID || len(review.Targets) != 1 ||
		review.Claims[0].Evidence[0].Quote != "\treturn amount > 0" ||
		len(review.Claims[0].Evidence[0].SnippetID) == 0 {
		t.Fatalf("unexpected review: %#v", review)
	}
	if _, err := time.Parse(time.RFC3339Nano, review.CreatedAt); err != nil {
		t.Fatalf("createdAt invalid: %v", err)
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Reviews) != 1 || doc.Reviews[0].ID != review.ID {
		t.Fatalf("review not persisted: %#v", doc)
	}
	states, err := ListStates(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || !states[0].Valid || len(states[0].Reasons) != 0 {
		t.Fatalf("review should be valid: %#v", states)
	}
}

func TestReviewVerdicts(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	cases := []struct {
		name    string
		claims  []ClaimInput
		missing []MissingBehaviorInput
		verdict string
	}{
		{
			name: "consistent",
			claims: []ClaimInput{{
				Text: "金额大于零时返回 true。", Status: ClaimSupported,
				Evidence: []EvidenceInput{evidenceAt(snippetID)},
			}},
			verdict: VerdictConsistent,
		},
		{
			name: "partial",
			claims: []ClaimInput{{
				Text: "金额大于零时返回 true。", Status: ClaimSupported,
				Evidence: []EvidenceInput{evidenceAt(snippetID)},
			}},
			missing: []MissingBehaviorInput{{
				Text:     "代码对小于等于零的金额返回 false，描述没有逐项列出。",
				Evidence: []EvidenceInput{evidenceAt(snippetID)},
			}},
			verdict: VerdictPartial,
		},
		{
			name: "contradictory",
			claims: []ClaimInput{{
				Text: "金额大于零时返回 false。", Status: ClaimContradicted,
				Evidence: []EvidenceInput{evidenceAt(snippetID)},
			}},
			verdict: VerdictContradictory,
		},
		{
			name: "insufficient",
			claims: []ClaimInput{{
				Text: "金额为负数时会返回错误。", Status: ClaimInsufficient,
			}},
			verdict: VerdictInsufficient,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := baseReviewInput(t, root, logicID, snippetID)
			input.Claims = tc.claims
			input.MissingBehaviors = tc.missing
			review, err := Add(root, input)
			if err != nil {
				t.Fatal(err)
			}
			if review.Verdict != tc.verdict {
				t.Fatalf("verdict = %s, want %s", review.Verdict, tc.verdict)
			}
		})
	}
	input := baseReviewInput(t, root, logicID, snippetID)
	input.Verdict = VerdictContradictory
	if _, err := Add(root, input); err == nil || !strings.Contains(err.Error(), "与逐条结论不一致") {
		t.Fatalf("wrong supplied verdict was accepted: %v", err)
	}
}

func TestReviewValidationRejectsBadInputs(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	base := baseReviewInput(t, root, logicID, snippetID)
	cases := []struct {
		name   string
		mutate func(*Input)
		want   string
	}{
		{"direction", func(in *Input) { in.Direction = "up" }, "direction"},
		{"logic id", func(in *Input) { in.LogicID = "ann-missing" }, "代码逻辑不存在"},
		{"logic hash", func(in *Input) { in.LogicHash = strings.Repeat("0", 64) }, "logicHash"},
		{"no targets", func(in *Input) { in.Targets = nil }, "targets 不能为空"},
		{"wrong code hash", func(in *Input) { in.Targets[0].CodeHash = strings.Repeat("0", 64) }, "codeHash"},
		{"unknown target", func(in *Input) {
			in.Targets = append(in.Targets, Target{SnippetID: "snip-missing", CodeHash: strings.Repeat("a", 64)})
		}, "代码片段不存在"},
		{"reviewer type", func(in *Input) { in.Reviewer.Type = "robot" }, "reviewer.type"},
		{"reviewer name", func(in *Input) { in.Reviewer.Name = " " }, "reviewer.name"},
		{"empty claims", func(in *Input) { in.Claims = nil }, "claims 至少需要一条"},
		{"supported without evidence", func(in *Input) { in.Claims[0].Evidence = nil }, "必须提供证据"},
		{"contradicted without evidence", func(in *Input) {
			in.Claims[0].Status = ClaimContradicted
			in.Claims[0].Evidence = nil
		}, "必须提供证据"},
		{"bad claim status", func(in *Input) { in.Claims[0].Status = "maybe" }, "status 不合法"},
		{"blank claim text", func(in *Input) { in.Claims[0].Text = " " }, "text 不能为空"},
		{"evidence outside snippet", func(in *Input) {
			in.Claims[0].Evidence[0] = EvidenceInput{SnippetID: snippetID, StartLine: 4, EndLine: 99}
		}, "行范围"},
		{"evidence from other snippet", func(in *Input) {
			in.Claims[0].Evidence[0].SnippetID = "snip-other"
		}, "不在 targets"},
		{"missing without evidence", func(in *Input) {
			in.MissingBehaviors = []MissingBehaviorInput{{Text: "未描述的行为"}}
		}, "必须提供证据"},
		{"verdict mismatch", func(in *Input) { in.Verdict = VerdictContradictory }, "不一致"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := base
			input.Targets = append([]Target(nil), base.Targets...)
			input.Claims = []ClaimInput{{
				Text: base.Claims[0].Text, Status: base.Claims[0].Status,
				Evidence: append([]EvidenceInput(nil), base.Claims[0].Evidence...),
			}}
			tc.mutate(&input)
			if _, err := Add(root, input); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want contains %q", err, tc.want)
			}
		})
	}
	if _, err := os.Stat(StorePath(root)); !os.IsNotExist(err) {
		t.Fatalf("failed reviews created a reviews file: %v", err)
	}
}

func TestReviewRejectsStaleTargets(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	input := baseReviewInput(t, root, logicID, snippetID)
	writeReviewFile(t, root, "src/order.go", "package order\n\nfunc validate(amount int) bool {\n\treturn amount >= 0\n}\n")
	if _, err := Add(root, input); err == nil || !strings.Contains(err.Error(), "没有当前可用") {
		t.Fatalf("stale snippet accepted: %v", err)
	}
	if _, err := BuildPrompt(root, logicID); err == nil || !strings.Contains(err.Error(), "没有当前可用") {
		t.Fatalf("prompt accepted stale snippet: %v", err)
	}
}

func TestLogicUpdateInvalidatesReview(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	if _, err := Add(root, baseReviewInput(t, root, logicID, snippetID)); err != nil {
		t.Fatal(err)
	}
	if _, err := annotations.Update(root, logicID, annotations.AddInput{
		Title: "校验订单金额", Statement: "金额小于等于零时返回 false，否则返回 true。",
	}); err != nil {
		t.Fatal(err)
	}
	states, err := ListStates(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || states[0].Valid || !strings.Contains(strings.Join(states[0].Reasons, "；"), "代码逻辑描述已变化") {
		t.Fatalf("logic update did not invalidate review: %#v", states)
	}
}

func TestCodeChangeAndReRecordInvalidatesAndAllowsNewReview(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	first, err := Add(root, baseReviewInput(t, root, logicID, snippetID))
	if err != nil {
		t.Fatal(err)
	}
	writeReviewFile(t, root, "src/order.go", "package order\n\nfunc validate(amount int) bool {\n\treturn amount >= 0\n}\n")
	states, err := ListStates(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || states[0].Valid ||
		!strings.Contains(strings.Join(states[0].Reasons, "；"), "目标代码片段已过期") {
		t.Fatalf("code change did not invalidate review: %#v", states)
	}
	recorded, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logicID}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Snippet.ID == snippetID {
		t.Fatal("re-record should create a new snapshot")
	}
	prompt, err := BuildPrompt(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	if len(prompt.Snippets) != 1 || prompt.Snippets[0].SnippetID != recorded.Snippet.ID ||
		!strings.Contains(prompt.Snippets[0].CodeText, "amount >= 0") {
		t.Fatalf("prompt should only contain the current fresh snapshot: %#v", prompt)
	}
	input := baseReviewInput(t, root, logicID, recorded.Snippet.ID)
	second, err := Add(root, input)
	if err != nil {
		t.Fatal(err)
	}
	states, err = ListStates(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]State{}
	for _, state := range states {
		byID[state.ID] = state
	}
	if !byID[second.ID].Valid || byID[first.ID].Valid {
		t.Fatalf("expected only newest review valid: %#v", states)
	}
}

func TestAddingSnippetInvalidatesReviewTargetSet(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	if _, err := Add(root, baseReviewInput(t, root, logicID, snippetID)); err != nil {
		t.Fatal(err)
	}
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logicID}, FilePath: "src/order.go", StartLine: 4, EndLine: 4,
	}); err != nil {
		t.Fatal(err)
	}
	states, err := ListStates(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || states[0].Valid ||
		!strings.Contains(strings.Join(states[0].Reasons, "；"), "未参与评审") {
		t.Fatalf("new target did not invalidate review: %#v", states)
	}
}

func TestCorruptReviewStoreIsNotOverwritten(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	input := baseReviewInput(t, root, logicID, snippetID)
	if err := os.MkdirAll(filepath.Join(root, StoreDir), 0o755); err != nil {
		t.Fatal(err)
	}
	broken := []byte("{ broken")
	if err := os.WriteFile(StorePath(root), broken, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(root, input); err == nil {
		t.Fatal("review accepted a corrupt store")
	}
	after, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(broken) {
		t.Fatal("corrupt review store was overwritten")
	}
	if _, err := Load(root); err == nil {
		t.Fatal("Load accepted a corrupt review store")
	}
}

func TestReviewJSONShape(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	review, err := Add(root, baseReviewInput(t, root, logicID, snippetID))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(review)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"logicId"`, `"logicHash"`, `"targets"`, `"claims"`, `"evidence"`, `"quote"`, `"verdict"`} {
		if !strings.Contains(string(data), key) {
			t.Fatalf("review JSON missing %s: %s", key, data)
		}
	}
}

func TestConcurrentReviewsAreNotLost(t *testing.T) {
	root, logicID, snippetID := setupReview(t)
	input := baseReviewInput(t, root, logicID, snippetID)
	const workers = 6
	var wait sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := Add(root, input); err != nil {
				errs <- err
			}
		}()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Reviews) != workers {
		t.Fatalf("lost reviews: got %d, want %d", len(doc.Reviews), workers)
	}
	seen := map[string]bool{}
	for _, review := range doc.Reviews {
		if seen[review.ID] {
			t.Fatalf("duplicate review ID %s", review.ID)
		}
		seen[review.ID] = true
	}
}
