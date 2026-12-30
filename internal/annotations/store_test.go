package annotations

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInitAndAddLogic(t *testing.T) {
	root := t.TempDir()
	path, created, err := Init(root)
	if err != nil {
		t.Fatal(err)
	}
	if !created || path != StorePath(root) {
		t.Fatalf("unexpected init result: %q %v", path, created)
	}
	if _, created, err := Init(root); err != nil || created {
		t.Fatalf("second init should be idempotent: %v %v", created, err)
	}

	first, err := Add(root, AddInput{
		Title: " 校验订单金额 ", Statement: " 金额不大于零时返回失败。 ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first.ID, "ann-") || len(first.ID) != len("ann-")+12 {
		t.Fatalf("unexpected id: %q", first.ID)
	}
	if first.Kind != "logic" || KindLabel(first.Kind) != "代码逻辑" {
		t.Fatalf("unexpected kind: %#v", first)
	}
	if first.Title != "校验订单金额" || first.Statement != "金额不大于零时返回失败。" {
		t.Fatalf("text not trimmed: %#v", first)
	}
	if first.Status != "active" {
		t.Fatalf("unexpected status: %#v", first)
	}
	if _, err := time.Parse(time.RFC3339Nano, first.CreatedAt); err != nil {
		t.Fatalf("createdAt invalid: %v", err)
	}
	if first.UpdatedAt != first.CreatedAt {
		t.Fatalf("initial timestamps differ: %#v", first)
	}

	second, err := Add(root, AddInput{
		Kind: "logic", Title: "返回小于等于零的判断结果", Statement: "金额小于等于零时返回 false，否则返回 true。",
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Annotations) != 2 || doc.SchemaVersion != SchemaVersion {
		t.Fatalf("unexpected doc: %#v", doc)
	}
	if found, ok := Find(doc.Annotations, second.ID); !ok || found.Title != second.Title {
		t.Fatalf("find failed: %#v %v", found, ok)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "parentId") || strings.Contains(string(data), "feature") {
		t.Fatalf("obsolete fields leaked into JSON: %s", data)
	}
}

func TestAddValidationDoesNotModifyStore(t *testing.T) {
	root := t.TempDir()
	if _, _, err := Init(root); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(root, AddInput{Title: "已有代码逻辑", Statement: "已有内容"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	cases := []AddInput{
		{Kind: "goal", Title: "x", Statement: "y"},
		{Kind: "feature", Title: "x", Statement: "y"},
		{Kind: "logic", Title: " ", Statement: "y"},
		{Kind: "logic", Title: "x", Statement: "\n"},
	}
	for _, input := range cases {
		if _, err := Add(root, input); err == nil {
			t.Fatalf("expected error for %#v", input)
		}
	}
	after, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("invalid add modified annotations file")
	}
}

func TestOldBusinessSchemaIsRejected(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, StoreDir), 0o755); err != nil {
		t.Fatal(err)
	}
	old := []byte(`{"schemaVersion":2,"annotations":[{"id":"ann-1","kind":"goal","title":"业务目标","statement":"旧业务注释","status":"active","createdAt":"2026-12-28T11:30:00Z","updatedAt":"2026-12-28T11:30:00Z"}]}`)
	if err := os.WriteFile(StorePath(root), old, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "不支持的代码逻辑库版本") {
		t.Fatalf("old business schema was accepted: %v", err)
	}
	after, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(old) {
		t.Fatal("old business schema was modified")
	}
}

func TestUpdateLogicPreservesIdentityAndChangesVersion(t *testing.T) {
	root := t.TempDir()
	created, err := Add(root, AddInput{Title: "校验金额", Statement: "金额大于零时返回 true。"})
	if err != nil {
		t.Fatal(err)
	}
	beforeHash := ContentHash(created)
	time.Sleep(2 * time.Millisecond)
	updated, err := Update(root, created.ID, AddInput{
		Title: "校验订单金额", Statement: "金额小于等于零时返回 false，大于零时返回 true。",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != created.ID || updated.Kind != "logic" || updated.Status != "active" ||
		updated.CreatedAt != created.CreatedAt || updated.UpdatedAt == created.UpdatedAt {
		t.Fatalf("identity or timing changed unexpectedly: created=%#v updated=%#v", created, updated)
	}
	if updated.Title != "校验订单金额" || !strings.Contains(updated.Statement, "小于等于零") {
		t.Fatalf("content not updated: %#v", updated)
	}
	if ContentHash(updated) == beforeHash {
		t.Fatal("content hash did not change")
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Annotations) != 1 || doc.Annotations[0].Title != updated.Title {
		t.Fatalf("store not updated: %#v", doc)
	}
}

func TestUpdateRejectsMissingAndInvalidContent(t *testing.T) {
	root := t.TempDir()
	if _, _, err := Init(root); err != nil {
		t.Fatal(err)
	}
	existing, err := Add(root, AddInput{Title: "校验金额", Statement: "金额大于零时返回 true。"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Update(root, "ann-missing", AddInput{Title: "x", Statement: "y"}); err == nil ||
		!strings.Contains(err.Error(), "代码逻辑不存在") {
		t.Fatalf("missing id accepted: %v", err)
	}
	before, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Update(root, existing.ID, AddInput{Title: " ", Statement: "y"}); err == nil {
		t.Fatal("blank title accepted")
	}
	if _, err := Update(root, existing.ID, AddInput{Kind: "goal", Title: "x", Statement: "y"}); err == nil {
		t.Fatal("old kind accepted")
	}
	after, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("invalid update modified annotations.json")
	}
}

func TestMalformedStoreIsNeverOverwritten(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, StoreDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := StorePath(root)
	bad := []byte(`{"schemaVersion":3,"annotations":[{"id":"ann-1"`)
	if err := os.WriteFile(path, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Init(root); err == nil {
		t.Fatal("init should refuse malformed store")
	}
	if _, err := Add(root, AddInput{Title: "x", Statement: "y"}); err == nil {
		t.Fatal("add should refuse malformed store")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(bad) {
		t.Fatal("malformed file was overwritten")
	}
}

func TestUnknownJSONFieldRejected(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, StoreDir), 0o755); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"schemaVersion":3,"annotations":[],"parentId":"ann-old"}`)
	if err := os.WriteFile(StorePath(root), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestConcurrentAddsAreNotLost(t *testing.T) {
	root := t.TempDir()
	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	ids := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			annotation, err := Add(root, AddInput{
				Title: "并发代码逻辑", Statement: "并发写入不能被覆盖",
			})
			if err != nil {
				errs <- err
				return
			}
			ids <- annotation.ID
		}()
	}
	wg.Wait()
	close(errs)
	close(ids)
	for err := range errs {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate id %s", id)
		}
		seen[id] = true
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Annotations) != workers || len(seen) != workers {
		t.Fatalf("lost concurrent logics: got %d expected %d", len(doc.Annotations), workers)
	}
	if _, err := os.Stat(filepath.Join(root, StoreDir, "annotations.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock file left behind: %v", err)
	}
}

func TestRenderList(t *testing.T) {
	root := t.TempDir()
	first, err := Add(root, AddInput{Title: "校验金额", Statement: "第一行\n第二行"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add(root, AddInput{Title: "返回判断结果", Statement: "金额大于零时返回 true。"}); err != nil {
		t.Fatal(err)
	}
	list, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	text := RenderList(list)
	if !strings.Contains(text, "[代码逻辑] "+first.ID+" 校验金额") ||
		!strings.Contains(text, "\n  第一行\n  第二行") ||
		!strings.Contains(text, "[代码逻辑]") {
		t.Fatalf("unexpected list:\n%s", text)
	}
	if strings.Contains(text, "└─") || strings.Contains(text, "功能") || strings.Contains(text, "业务注释") {
		t.Fatalf("obsolete hierarchy or feature wording in list:\n%s", text)
	}
}
