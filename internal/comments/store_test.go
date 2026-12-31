package comments

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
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

func TestContentHash(t *testing.T) {
	comment := Annotation{ID: "cmt-0123456789ab", LogicID: "ann-x", Text: "金额必须大于零"}
	sum := sha256.Sum256([]byte("comment-v1\x00cmt-0123456789ab\x00金额必须大于零"))
	if got, want := ContentHash(comment), hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("ContentHash=%s want=%s", got, want)
	}
	empty := Annotation{ID: "cmt-0123456789ab", Text: ""}
	emptySum := sha256.Sum256([]byte("comment-v1\x00cmt-0123456789ab\x00"))
	if got := ContentHash(empty); got != hex.EncodeToString(emptySum[:]) {
		t.Fatalf("empty ContentHash=%s", got)
	}
	if ContentHash(comment) == ContentHash(empty) {
		t.Fatal("text should affect ContentHash")
	}
	changed := comment
	changed.ID = "cmt-ffffffffffff"
	if ContentHash(comment) == ContentHash(changed) {
		t.Fatal("id should affect ContentHash")
	}
}

func TestCreateAndLoadComment(t *testing.T) {
	root := t.TempDir()
	logic := addLogic(t, root, "校验订单金额")
	created, err := Create(root, CreateInput{LogicID: logic.ID, Text: "金额必须大于零；等于零或负数时拒绝。"})
	if err != nil {
		t.Fatal(err)
	}
	if len(created.ID) != len("cmt-")+12 || !strings.HasPrefix(created.ID, "cmt-") {
		t.Fatalf("unexpected id: %q", created.ID)
	}
	if created.LogicID != logic.ID || created.Text != "金额必须大于零；等于零或负数时拒绝。" {
		t.Fatalf("unexpected comment: %#v", created)
	}
	if _, err := time.Parse(time.RFC3339Nano, created.CreatedAt); err != nil {
		t.Fatalf("createdAt invalid: %v", err)
	}
	if _, err := time.Parse(time.RFC3339Nano, created.UpdatedAt); err != nil {
		t.Fatalf("updatedAt invalid: %v", err)
	}
	if created.CreatedAt != created.UpdatedAt {
		t.Fatalf("new comment timestamps differ: %#v", created)
	}

	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != SchemaVersion || doc.Comments == nil || len(doc.Comments) != 1 ||
		doc.Comments[0] != created {
		t.Fatalf("unexpected loaded document: %#v", doc)
	}

	// 空注释是合法输入，必须原样保存空字符串。
	empty, err := Create(root, CreateInput{LogicID: logic.ID, Text: ""})
	if err != nil {
		t.Fatalf("empty comment rejected: %v", err)
	}
	if empty.Text != "" || empty.ID == created.ID {
		t.Fatalf("unexpected empty comment: %#v", empty)
	}
	list, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("comment count=%d", len(list))
	}
	raw, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	var stored Document
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.SchemaVersion != 1 || stored.Comments == nil || len(stored.Comments) != 2 {
		t.Fatalf("unexpected stored file: %s", raw)
	}
}

func TestCreateRejectsInvalidInput(t *testing.T) {
	root := t.TempDir()
	logic := addLogic(t, root, "校验订单金额")

	if _, err := Create(root, CreateInput{LogicID: "", Text: "x"}); err == nil {
		t.Fatal("empty logicId accepted")
	}
	if _, err := Create(root, CreateInput{LogicID: "ann-missing", Text: "x"}); err == nil {
		t.Fatal("missing logic accepted")
	}
	if _, err := Create(root, CreateInput{LogicID: logic.ID, Text: strings.Repeat("字", MaxTextLength+1)}); err == nil {
		t.Fatal("too long text accepted")
	}
	// 按 Unicode 字符计数：恰好 20000 个多字节字符是合法边界。
	if _, err := Create(root, CreateInput{LogicID: logic.ID, Text: strings.Repeat("字", MaxTextLength)}); err != nil {
		t.Fatalf("max-length text rejected: %v", err)
	}

	// 非 active 的代码逻辑不能被写入注释。
	doc, err := annotations.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	doc.Annotations[0].Status = "draft"
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(annotations.StorePath(root), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(root, CreateInput{LogicID: logic.ID, Text: "x"}); err == nil {
		t.Fatal("draft logic accepted")
	}
}

func TestLoadRejectsInvalidDocuments(t *testing.T) {
	root := t.TempDir()
	logic := addLogic(t, root, "校验订单金额")
	valid := Annotation{
		ID: "cmt-0123456789ab", LogicID: logic.ID, Text: "x",
		CreatedAt: "2026-12-30T10:00:00Z", UpdatedAt: "2026-12-30T10:00:00Z",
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
	writeValid := func() {
		write(Document{SchemaVersion: SchemaVersion, Comments: []Annotation{valid}})
	}
	assertInvalid := func(name string) {
		t.Helper()
		if _, err := Load(root); err == nil {
			t.Fatalf("%s: invalid document accepted", name)
		}
	}

	writeValid()
	if _, err := Load(root); err != nil {
		t.Fatalf("valid document rejected: %v", err)
	}

	write(Document{SchemaVersion: 2, Comments: []Annotation{valid}})
	assertInvalid("wrong schema version")

	write(Document{SchemaVersion: SchemaVersion, Comments: nil})
	assertInvalid("nil comments")

	duplicate := valid
	duplicate.ID = "cmt-ffffffffffff"
	write(Document{SchemaVersion: SchemaVersion, Comments: []Annotation{valid, duplicate}})
	if _, err := Load(root); err != nil {
		t.Fatalf("two comments with distinct ids rejected: %v", err)
	}
	duplicate.ID = valid.ID
	write(Document{SchemaVersion: SchemaVersion, Comments: []Annotation{valid, duplicate}})
	assertInvalid("duplicate id")

	missingRef := valid
	missingRef.LogicID = "ann-missing"
	write(Document{SchemaVersion: SchemaVersion, Comments: []Annotation{missingRef}})
	assertInvalid("missing logic reference")

	emptyRef := valid
	emptyRef.LogicID = ""
	write(Document{SchemaVersion: SchemaVersion, Comments: []Annotation{emptyRef}})
	assertInvalid("empty logic reference")

	tooLong := valid
	tooLong.Text = strings.Repeat("x", MaxTextLength+1)
	write(Document{SchemaVersion: SchemaVersion, Comments: []Annotation{tooLong}})
	assertInvalid("too long text")

	badTime := valid
	badTime.CreatedAt = "not-a-time"
	write(Document{SchemaVersion: SchemaVersion, Comments: []Annotation{badTime}})
	assertInvalid("bad createdAt")

	// 不允许未知字段。
	raw, err := json.Marshal(Document{SchemaVersion: SchemaVersion, Comments: []Annotation{valid}})
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw[:len(raw)-1], []byte(`,"extra":true}`)...)
	if err := os.WriteFile(StorePath(root), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	assertInvalid("unknown field")
}

func TestLoadMissingFileReturnsEmpty(t *testing.T) {
	root := t.TempDir()
	addLogic(t, root, "校验订单金额")
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != SchemaVersion || doc.Comments == nil || len(doc.Comments) != 0 {
		t.Fatalf("unexpected empty document: %#v", doc)
	}
}

func TestInitIsIdempotent(t *testing.T) {
	root := t.TempDir()
	addLogic(t, root, "校验订单金额")
	path, created, err := Init(root)
	if err != nil || !created {
		t.Fatalf("first Init: created=%v err=%v", created, err)
	}
	if _, err := Create(root, CreateInput{LogicID: "ann-missing", Text: "x"}); err == nil {
		t.Fatal("unexpected success")
	}
	// Init 必须在已有内容时不覆盖。
	logic, err := annotations.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(root, CreateInput{LogicID: logic.Annotations[0].ID, Text: "保留"}); err != nil {
		t.Fatal(err)
	}
	if _, created, err := Init(root); err != nil || created {
		t.Fatalf("second Init: created=%v err=%v", created, err)
	}
	doc, err := Load(root)
	if err != nil || len(doc.Comments) != 1 || doc.Comments[0].Text != "保留" {
		t.Fatalf("Init overwrote comments: %#v err=%v", doc, err)
	}
	if path != StorePath(root) {
		t.Fatalf("path=%s", path)
	}
}

func TestCreateConcurrent(t *testing.T) {
	root := t.TempDir()
	logic := addLogic(t, root, "并发写入")
	const workers = 8
	var wg sync.WaitGroup
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			created, err := Create(root, CreateInput{
				LogicID: logic.ID, Text: strings.Repeat("x", i+1),
			})
			if err != nil {
				errs <- err
				return
			}
			ids <- created.ID
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Create failed: %v", err)
	}
	seen := make(map[string]bool)
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate id: %s", id)
		}
		seen[id] = true
	}
	if len(seen) != workers {
		t.Fatalf("created %d comments, want %d", len(seen), workers)
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Comments) != workers {
		t.Fatalf("stored %d comments, want %d", len(doc.Comments), workers)
	}
}
