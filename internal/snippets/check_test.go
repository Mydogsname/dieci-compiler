package snippets

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAllReportsFreshMovedChanged(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	checks, err := CheckAll(p.root)
	if err != nil {
		t.Fatal(err)
	}
	summary := SummarizeChecks(checks)
	if len(checks) != 1 || checks[0].Status != CheckFresh || summary.Fresh != 1 || summary.Total != 1 {
		t.Fatalf("expected fresh check: %#v %#v", checks, summary)
	}

	writeProjectFile(t, p.root, "src/order.go", "// moved\n// down\n"+sampleCode)
	checks, err = CheckAll(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if checks[0].Status != CheckMoved || checks[0].CurrentStartLine != 5 || checks[0].CurrentEndLine != 7 ||
		!strings.Contains(checks[0].Message, "5-7") {
		t.Fatalf("expected moved check: %#v", checks[0])
	}

	writeProjectFile(t, p.root, "src/order.go", "// moved\n// down\npackage order\n\nfunc validate(amount int) bool {\n\treturn amount >= 0\n}\n")
	checks, err = CheckAll(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if checks[0].Status != CheckChanged {
		t.Fatalf("expected changed check: %#v", checks[0])
	}
	summary = SummarizeChecks(checks)
	if summary.Changed != 1 || summary.Fresh != 0 {
		t.Fatalf("unexpected summary: %#v", summary)
	}
}

func TestCheckAllReportsMissingAndUnreadable(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.root, "src", "order.go")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	checks, err := CheckAll(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if checks[0].Status != CheckMissing {
		t.Fatalf("expected missing check: %#v", checks[0])
	}
	if err := os.WriteFile(path, []byte{0xff, 0xfe, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	checks, err = CheckAll(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if checks[0].Status != CheckUnreadable {
		t.Fatalf("expected unreadable check: %#v", checks[0])
	}
	summary := SummarizeChecks(checks)
	if summary.Missing != 0 || summary.Unreadable != 1 {
		t.Fatalf("unexpected summary: %#v", summary)
	}
}

func TestCheckDoesNotModifySnippetStore(t *testing.T) {
	p := setupProject(t)
	if _, err := Record(p.root, Input{
		LogicIDs: []string{p.logic}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(StorePath(p.root))
	if err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, p.root, "src/order.go", "changed\n")
	if _, err := CheckAll(p.root); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(StorePath(p.root))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("check modified snippets.json")
	}
}
