package annotations

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestInitAndAdd(t *testing.T) {
	root := t.TempDir()
	path, created, err := Init(root)
	if err != nil {
		t.Fatal(err)
	}
	if !created || path != StorePath(root) {
		t.Fatalf("unexpected init result: %q %v", path, created)
	}
	if _, _, err := Init(root); err != nil {
		t.Fatal(err)
	}
	if _, created, err := Init(root); err != nil || created {
		t.Fatalf("second init should be idempotent: %v %v", created, err)
	}

	goal, err := Add(root, AddInput{
		Kind: "goal", Title: " 收集注释 ", Statement: " 第一版只收集 AI 写的注释。 ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(goal.ID, "ann-") || len(goal.ID) != len("ann-")+12 {
		t.Fatalf("unexpected id: %q", goal.ID)
	}
	if goal.Title != "收集注释" || goal.Statement != "第一版只收集 AI 写的注释。" {
		t.Fatalf("text not trimmed: %#v", goal)
	}
	if goal.Status != "active" || goal.ParentID != "" || goal.CreatedAt == "" {
		t.Fatalf("unexpected annotation: %#v", goal)
	}
	requirement, err := Add(root, AddInput{
		Kind: "requirement", Title: "层级注释", Statement: "注释可以挂在父注释下面。", ParentID: goal.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if requirement.ParentID != goal.ID {
		t.Fatalf("parent not saved: %#v", requirement)
	}

	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Annotations) != 2 || doc.SchemaVersion != SchemaVersion {
		t.Fatalf("unexpected doc: %#v", doc)
	}
	if found, ok := Find(doc.Annotations, requirement.ID); !ok || found.Title != "层级注释" {
		t.Fatalf("find failed: %#v %v", found, ok)
	}
}

func TestAddValidationDoesNotModifyStore(t *testing.T) {
	root := t.TempDir()
	if _, _, err := Init(root); err != nil {
		t.Fatal(err)
	}
	goal, err := Add(root, AddInput{Kind: "goal", Title: "目标", Statement: "已有内容"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	cases := []AddInput{
		{Kind: "invalid", Title: "x", Statement: "y"},
		{Kind: "note", Title: " ", Statement: "y"},
		{Kind: "note", Title: "x", Statement: "\n"},
		{Kind: "note", Title: "x", Statement: "y", ParentID: "ann-does-not-exist"},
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
	if _, err := Add(root, AddInput{Kind: "note", Title: "x", Statement: "y", ParentID: goal.ID + "-missing"}); err == nil {
		t.Fatal("missing parent accepted")
	}
}

func TestFeatureMustBeUnderBusinessAnnotation(t *testing.T) {
	root := t.TempDir()
	goal, err := Add(root, AddInput{Kind: "goal", Title: "目标", Statement: "业务目标"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add(root, AddInput{Kind: "feature", Title: "孤立功能", Statement: "没有父注释"}); err == nil {
		t.Fatal("feature without parent accepted")
	}
	if _, err := Add(root, AddInput{
		Kind: "feature", Title: "坏父级", Statement: "父级不存在", ParentID: "ann-missing",
	}); err == nil {
		t.Fatal("feature with missing parent accepted")
	}
	requirement, err := Add(root, AddInput{
		Kind: "requirement", Title: "需求", Statement: "业务需求", ParentID: goal.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	feature, err := Add(root, AddInput{
		Kind: "feature", Title: "功能", Statement: "具体做一件事", ParentID: requirement.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	nested, err := Add(root, AddInput{
		Kind: "feature", Title: "子功能", Statement: "功能下面还能细分功能", ParentID: feature.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if nested.ParentID != feature.ID {
		t.Fatalf("nested feature parent wrong: %#v", nested)
	}
	if _, err := Add(root, AddInput{
		Kind: "note", Title: "业务挂在功能下", Statement: "不允许反向层级", ParentID: feature.ID,
	}); err == nil {
		t.Fatal("business annotation under feature accepted")
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != SchemaVersion {
		t.Fatalf("schema version = %d, want %d", doc.SchemaVersion, SchemaVersion)
	}
}

func TestMalformedStoreIsNeverOverwritten(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, StoreDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := StorePath(root)
	bad := []byte(`{"schemaVersion":1,"annotations":[{"id":"ann-1"`)
	if err := os.WriteFile(path, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Init(root); err == nil {
		t.Fatal("init should refuse malformed store")
	}
	if _, err := Add(root, AddInput{Kind: "note", Title: "x", Statement: "y"}); err == nil {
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
	data := []byte(`{"schemaVersion":1,"annotations":[],"unexpected":true}`)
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
		go func(i int) {
			defer wg.Done()
			annotation, err := Add(root, AddInput{
				Kind: "note", Title: "并发注释", Statement: "并发写入不能被覆盖",
			})
			if err != nil {
				errs <- err
				return
			}
			ids <- annotation.ID
		}(i)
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
		t.Fatalf("lost concurrent annotations: got %d expected %d", len(doc.Annotations), workers)
	}
	if _, err := os.Stat(filepath.Join(root, StoreDir, "annotations.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock file left behind: %v", err)
	}
}

func TestRenderTree(t *testing.T) {
	root := t.TempDir()
	goal, err := Add(root, AddInput{Kind: "goal", Title: "目标", Statement: "总目标"})
	if err != nil {
		t.Fatal(err)
	}
	requirement, err := Add(root, AddInput{Kind: "requirement", Title: "需求", Statement: "第一行\n第二行", ParentID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add(root, AddInput{Kind: "acceptance", Title: "验收", Statement: "通过测试", ParentID: requirement.ID}); err != nil {
		t.Fatal(err)
	}
	list, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	tree := RenderTree(list)
	if !strings.Contains(tree, "[目标] "+goal.ID+" 目标") ||
		!strings.Contains(tree, "  └─ [需求] "+requirement.ID+" 需求") ||
		!strings.Contains(tree, "    第一行") ||
		!strings.Contains(tree, "    第二行") ||
		!strings.Contains(tree, "    └─ [验收]") {
		t.Fatalf("unexpected tree:\n%s", tree)
	}
	data, _ := json.Marshal(list)
	if len(data) == 0 {
		t.Fatal("json marshal failed")
	}
}
