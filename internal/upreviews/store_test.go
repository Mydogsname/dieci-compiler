package upreviews

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/comments"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
)

func addLogic(t *testing.T, root, title string) annotations.Annotation {
	t.Helper()
	annotation, err := annotations.Add(root, annotations.AddInput{
		Kind: "logic", Title: title, Statement: "读取输入并返回结果。",
	})
	if err != nil {
		t.Fatal(err)
	}
	return annotation
}

func setup(t *testing.T, root, title, text string) (annotations.Annotation, comments.Annotation) {
	t.Helper()
	logic := addLogic(t, root, title)
	comment, err := comments.Create(root, comments.CreateInput{LogicID: logic.ID, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return logic, comment
}

func TestCreateAllResults(t *testing.T) {
	root := t.TempDir()
	logic, comment := setup(t, root, "校验订单金额", "金额必须大于零。")
	currentLogic, err := annotations.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	logicNow, _ := annotations.Find(currentLogic.Annotations, logic.ID)

	results := []string{
		reviews.VerdictConsistent, reviews.VerdictPartial,
		reviews.VerdictContradictory, reviews.VerdictInsufficient,
	}
	for _, result := range results {
		created, err := Create(root, Input{LogicID: logic.ID, CommentID: comment.ID, Result: result}, "reviewer-ai")
		if err != nil {
			t.Fatalf("Create(%s): %v", result, err)
		}
		if !strings.HasPrefix(created.ID, "urev-") || len(created.ID) != len("urev-")+12 {
			t.Fatalf("unexpected id: %q", created.ID)
		}
		if created.Direction != DirectionUp || created.LogicID != logic.ID || created.CommentID != comment.ID {
			t.Fatalf("unexpected references: %#v", created)
		}
		if created.LogicHash != reviews.LogicHash(logicNow) {
			t.Fatalf("logicHash=%s want=%s", created.LogicHash, reviews.LogicHash(logicNow))
		}
		if created.CommentHash != comments.ContentHash(comment) {
			t.Fatalf("commentHash=%s want=%s", created.CommentHash, comments.ContentHash(comment))
		}
		if created.Result != result {
			t.Fatalf("result=%s want=%s", created.Result, result)
		}
		if created.Reviewer.Type != reviews.ReviewerAI || created.Reviewer.Name != "reviewer-ai" {
			t.Fatalf("unexpected reviewer: %#v", created.Reviewer)
		}
		if _, err := time.Parse(time.RFC3339Nano, created.CreatedAt); err != nil {
			t.Fatalf("createdAt invalid: %v", err)
		}
	}

	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != 1 || doc.Reviews == nil || len(doc.Reviews) != len(results) {
		t.Fatalf("unexpected stored document: %#v", doc)
	}
	seen := make(map[string]bool)
	for _, review := range doc.Reviews {
		if seen[review.ID] {
			t.Fatalf("duplicate id: %s", review.ID)
		}
		seen[review.ID] = true
	}
	list, err := List(root)
	if err != nil || len(list) != len(results) {
		t.Fatalf("List len=%d err=%v", len(list), err)
	}

	raw, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	var stored Document
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.SchemaVersion != 1 || stored.Reviews == nil || len(stored.Reviews) != len(results) {
		t.Fatalf("unexpected file: %s", raw)
	}
}

func TestCreateRejectsInvalidInput(t *testing.T) {
	root := t.TempDir()
	logic, comment := setup(t, root, "校验订单金额", "金额必须大于零。")
	otherLogic, otherComment := setup(t, root, "格式化订单", "输出固定宽度。")

	cases := []struct {
		name  string
		input Input
		who   string
	}{
		{"empty logicId", Input{LogicID: "", CommentID: comment.ID, Result: reviews.VerdictConsistent}, "ai"},
		{"missing logic", Input{LogicID: "ann-missing", CommentID: comment.ID, Result: reviews.VerdictConsistent}, "ai"},
		{"empty commentId", Input{LogicID: logic.ID, CommentID: "", Result: reviews.VerdictConsistent}, "ai"},
		{"missing comment", Input{LogicID: logic.ID, CommentID: "cmt-missing", Result: reviews.VerdictConsistent}, "ai"},
		{"comment of another logic", Input{LogicID: logic.ID, CommentID: otherComment.ID, Result: reviews.VerdictConsistent}, "ai"},
		{"empty result", Input{LogicID: logic.ID, CommentID: comment.ID, Result: ""}, "ai"},
		{"unknown result", Input{LogicID: logic.ID, CommentID: comment.ID, Result: "maybe"}, "ai"},
		{"uppercase result", Input{LogicID: logic.ID, CommentID: comment.ID, Result: "CONSISTENT"}, "ai"},
		{"empty reviewer", Input{LogicID: logic.ID, CommentID: comment.ID, Result: reviews.VerdictConsistent}, "  "},
		{"long reviewer", Input{LogicID: logic.ID, CommentID: comment.ID, Result: reviews.VerdictConsistent}, strings.Repeat("x", 201)},
	}
	for _, tc := range cases {
		if _, err := Create(root, tc.input, tc.who); err == nil {
			t.Fatalf("%s: invalid input accepted", tc.name)
		}
	}
	if _, err := Create(root, Input{LogicID: otherLogic.ID, CommentID: otherComment.ID, Result: reviews.VerdictConsistent}, "ai"); err != nil {
		t.Fatalf("valid other pair rejected: %v", err)
	}

	// 非 active 的代码逻辑不能被评审。
	doc, err := annotations.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for i := range doc.Annotations {
		if doc.Annotations[i].ID == logic.ID {
			doc.Annotations[i].Status = "done"
		}
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(annotations.StorePath(root), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(root, Input{LogicID: logic.ID, CommentID: comment.ID, Result: reviews.VerdictConsistent}, "ai"); err == nil {
		t.Fatal("non-active logic accepted")
	}
}

func TestCreateDoesNotTouchDownReviewStore(t *testing.T) {
	root := t.TempDir()
	logic, comment := setup(t, root, "校验订单金额", "金额必须大于零。")
	if _, err := Create(root, Input{LogicID: logic.ID, CommentID: comment.ID, Result: reviews.VerdictPartial}, "ai"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reviews.StorePath(root)); !os.IsNotExist(err) {
		t.Fatalf("downward review store was touched: %v", err)
	}
	// 注释内容不受向上评审影响。
	doc, err := comments.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Comments) != 1 || doc.Comments[0].Text != "金额必须大于零。" {
		t.Fatalf("comments changed: %#v", doc)
	}
}

func TestLoadRejectsInvalidDocuments(t *testing.T) {
	root := t.TempDir()
	logic, comment := setup(t, root, "校验订单金额", "金额必须大于零。")
	valid := Review{
		ID:          "urev-0123456789ab",
		Direction:   DirectionUp,
		LogicID:     logic.ID,
		LogicHash:   reviews.LogicHash(logic),
		CommentID:   comment.ID,
		CommentHash: comments.ContentHash(comment),
		Result:      reviews.VerdictConsistent,
		Reviewer:    reviews.Reviewer{Type: reviews.ReviewerAI, Name: "ai"},
		CreatedAt:   "2026-12-30T10:00:00Z",
	}
	write := func(value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(StorePath(root), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeDoc := func(review Review) {
		write(Document{SchemaVersion: SchemaVersion, Reviews: []Review{review}})
	}
	assertInvalid := func(name string) {
		t.Helper()
		if _, err := Load(root); err == nil {
			t.Fatalf("%s: invalid document accepted", name)
		}
	}

	writeDoc(valid)
	if _, err := Load(root); err != nil {
		t.Fatalf("valid document rejected: %v", err)
	}

	write(Document{SchemaVersion: 2, Reviews: []Review{valid}})
	assertInvalid("wrong schema version")

	write(Document{SchemaVersion: SchemaVersion, Reviews: nil})
	assertInvalid("nil reviews")

	duplicate := valid
	duplicate.ID = "urev-ffffffffffff"
	write(Document{SchemaVersion: SchemaVersion, Reviews: []Review{valid, duplicate}})
	if _, err := Load(root); err != nil {
		t.Fatalf("two reviews with distinct ids rejected: %v", err)
	}
	duplicate.ID = valid.ID
	write(Document{SchemaVersion: SchemaVersion, Reviews: []Review{valid, duplicate}})
	assertInvalid("duplicate id")

	mutations := []struct {
		name   string
		mutate func(*Review)
	}{
		{"direction", func(r *Review) { r.Direction = reviews.DirectionDown }},
		{"empty logicId", func(r *Review) { r.LogicID = "" }},
		{"short logicHash", func(r *Review) { r.LogicHash = "abc" }},
		{"non-hex logicHash", func(r *Review) { r.LogicHash = strings.Repeat("z", 64) }},
		{"empty commentId", func(r *Review) { r.CommentID = "" }},
		{"short commentHash", func(r *Review) { r.CommentHash = "abc" }},
		{"invalid result", func(r *Review) { r.Result = "maybe" }},
		{"human reviewer", func(r *Review) { r.Reviewer.Type = reviews.ReviewerHuman }},
		{"empty reviewer name", func(r *Review) { r.Reviewer.Name = "  " }},
		{"long reviewer name", func(r *Review) { r.Reviewer.Name = strings.Repeat("x", 201) }},
		{"bad createdAt", func(r *Review) { r.CreatedAt = "not-a-time" }},
	}
	for _, tc := range mutations {
		review := valid
		tc.mutate(&review)
		writeDoc(review)
		assertInvalid(tc.name)
	}

	raw, err := json.Marshal(Document{SchemaVersion: SchemaVersion, Reviews: []Review{valid}})
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw[:len(raw)-1], []byte(`,"extra":true}`)...)
	if err := os.WriteFile(StorePath(root), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	assertInvalid("unknown field")

	// 结束时恢复合法文件，便于确认 Load 在处理过非法内容后仍能读取合法数据。
	writeDoc(valid)
	if _, err := Load(root); err != nil {
		t.Fatalf("restored valid document rejected: %v", err)
	}
}

func TestCommentHashBindsReviewToCommentVersion(t *testing.T) {
	root := t.TempDir()
	logic, comment := setup(t, root, "校验订单金额", "金额必须大于零。")
	created, err := Create(root, Input{LogicID: logic.ID, CommentID: comment.ID, Result: reviews.VerdictConsistent}, "ai")
	if err != nil {
		t.Fatal(err)
	}
	changed := comment
	changed.Text = "金额可以为零。"
	if comments.ContentHash(changed) == created.CommentHash {
		t.Fatal("commentHash did not change with comment text")
	}
	// 评审记录保存的是写入时的注释哈希，不随注释库当前内容变化。
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Reviews) != 1 || doc.Reviews[0].CommentHash != comments.ContentHash(comment) {
		t.Fatalf("unexpected stored hash: %#v", doc)
	}
}

func TestLoadMissingFileReturnsEmptyAndInit(t *testing.T) {
	root := t.TempDir()
	addLogic(t, root, "校验订单金额")
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != SchemaVersion || doc.Reviews == nil || len(doc.Reviews) != 0 {
		t.Fatalf("unexpected empty document: %#v", doc)
	}
	path, created, err := Init(root)
	if err != nil || !created || path != StorePath(root) {
		t.Fatalf("Init: path=%s created=%v err=%v", path, created, err)
	}
	if _, created, err := Init(root); err != nil || created {
		t.Fatalf("second Init: created=%v err=%v", created, err)
	}
	if _, err := Load(root); err != nil {
		t.Fatalf("Load after Init: %v", err)
	}
}

func TestCreatePreservesExistingDownReviewStore(t *testing.T) {
	root := t.TempDir()
	logic, comment := setup(t, root, "校验订单金额", "金额必须大于零。")
	path := reviews.StorePath(root)
	original := []byte("{\n  \"schemaVersion\": 1,\n  \"reviews\": []\n}\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(root, Input{
		LogicID: logic.ID, CommentID: comment.ID, Result: reviews.VerdictConsistent,
	}, "ai"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(original) {
		t.Fatalf("existing reviews.json was modified: %s", after)
	}
	if _, err := os.Stat(StorePath(root)); err != nil {
		t.Fatalf("up-reviews store was not written: %v", err)
	}
}

func TestLoadRejectsEmptyReferences(t *testing.T) {
	root := t.TempDir()
	logic, comment := setup(t, root, "校验订单金额", "金额必须大于零。")
	valid := Review{
		ID:          "urev-0123456789ab",
		Direction:   DirectionUp,
		LogicID:     logic.ID,
		LogicHash:   reviews.LogicHash(logic),
		CommentID:   comment.ID,
		CommentHash: comments.ContentHash(comment),
		Result:      reviews.VerdictConsistent,
		Reviewer:    reviews.Reviewer{Type: reviews.ReviewerAI, Name: "ai"},
		CreatedAt:   "2026-12-30T10:00:00Z",
	}
	cases := []struct {
		name   string
		mutate func(*Review)
	}{
		{"empty logicId", func(r *Review) { r.LogicID = "" }},
		{"empty commentId", func(r *Review) { r.CommentID = "" }},
	}
	for _, tc := range cases {
		review := valid
		tc.mutate(&review)
		raw, err := json.Marshal(Document{SchemaVersion: SchemaVersion, Reviews: []Review{review}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(StorePath(root), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(root); err == nil {
			t.Fatalf("%s: invalid document accepted", tc.name)
		}
	}
}

func TestCreateRejectsUnknownAndUppercaseResult(t *testing.T) {
	root := t.TempDir()
	logic, comment := setup(t, root, "校验订单金额", "金额必须大于零。")
	for _, result := range []string{"maybe", "CONSISTENT"} {
		if _, err := Create(root, Input{
			LogicID: logic.ID, CommentID: comment.ID, Result: result,
		}, "ai"); err == nil {
			t.Fatalf("invalid result %q accepted", result)
		}
	}
}
