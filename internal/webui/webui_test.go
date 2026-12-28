package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/bindings"
)

func TestValidateListenAddr(t *testing.T) {
	good := []string{"127.0.0.1:4173", "localhost:4173", "[::1]:4173"}
	for _, addr := range good {
		if err := ValidateListenAddr(addr); err != nil {
			t.Fatalf("%s should be allowed: %v", addr, err)
		}
	}
	bad := []string{"0.0.0.0:4173", "192.168.1.2:4173", ":4173", "127.0.0.1", "http://127.0.0.1"}
	for _, addr := range bad {
		if err := ValidateListenAddr(addr); err == nil {
			t.Fatalf("%s should be rejected", addr)
		}
	}
}

func TestHandlerServesDataAndReadonlyPage(t *testing.T) {
	root := t.TempDir()
	goal, err := annotations.Add(root, annotations.AddInput{
		Kind: "goal", Title: "目标", Statement: "人的只读查看界面。",
	})
	if err != nil {
		t.Fatal(err)
	}
	requirement, err := annotations.Add(root, annotations.AddInput{
		Kind: "requirement", Title: "查看代码关系", Statement: "显示注释对应的 Git 文件。", ParentID: goal.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := 33
	if _, _, err := bindings.AddMany(root, []bindings.Input{{
		AnnotationID: requirement.ID, CommitSHA: strings.Repeat("a", 40),
		Path: "src/order.go", Relation: "implements",
		ContentSHA256: strings.Repeat("b", 64), ByteLen: 1234,
		LineCount: &lines,
	}}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(Handler(root))
	defer server.Close()

	response, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	html, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || !strings.Contains(string(html), "dieci 注释") ||
		!strings.Contains(string(html), "只读浏览") {
		t.Fatalf("unexpected page: %d %s", response.StatusCode, html[:min(len(html), 200)])
	}

	response, err = http.Get(server.URL + "/api/data")
	if err != nil {
		t.Fatal(err)
	}
	var data payload
	if err := json.NewDecoder(response.Body).Decode(&data); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected API response: %d %s", response.StatusCode, response.Header.Get("Cache-Control"))
	}
	if len(data.Annotations) != 2 || len(data.Bindings) != 1 ||
		data.Bindings[0].Path != "src/order.go" || data.Bindings[0].AnnotationID != requirement.ID {
		t.Fatalf("unexpected API data: %#v", data)
	}

	response, err = http.Get(server.URL + "/missing")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown path should 404, got %d", response.StatusCode)
	}

	response, err = http.Post(server.URL+"/api/data", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST should be 405, got %d", response.StatusCode)
	}
}

func TestHandlerWithoutStoreIsActionable(t *testing.T) {
	server := httptest.NewServer(Handler(t.TempDir()))
	defer server.Close()
	response, err := http.Get(server.URL + "/api/data")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "dieci init") {
		t.Fatalf("unexpected response: %d %s", response.StatusCode, body)
	}
}
