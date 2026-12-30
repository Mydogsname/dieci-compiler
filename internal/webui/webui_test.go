package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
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
	logic, err := annotations.Add(root, annotations.AddInput{
		Title: "校验金额", Statement: "金额不大于零时返回 false，否则返回 true。",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "order.go"), []byte("if amount <= 0 {\n    return error\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logic.ID}, FilePath: "src/order.go",
		StartLine: 1, EndLine: 2, Relation: "implements",
	}); err != nil {
		t.Fatal(err)
	}
	prompt, err := reviews.BuildPrompt(root, logic.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reviews.Add(root, reviews.Input{
		Direction: reviews.DirectionDown,
		LogicID:   prompt.Logic.ID,
		LogicHash: prompt.Logic.LogicHash,
		Targets: []reviews.Target{{
			SnippetID: prompt.Snippets[0].SnippetID, CodeHash: prompt.Snippets[0].CodeHash,
		}},
		Reviewer: reviews.Reviewer{Type: reviews.ReviewerAI, Name: "web-test"},
		Claims: []reviews.ClaimInput{{
			Text: "金额不大于零时返回错误。", Status: reviews.ClaimSupported,
			Evidence: []reviews.EvidenceInput{{
				SnippetID: prompt.Snippets[0].SnippetID, StartLine: 1, EndLine: 2,
			}},
		}},
	}); err != nil {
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
	if response.StatusCode != 200 || !strings.Contains(string(html), "dieci 代码逻辑") ||
		!strings.Contains(string(html), "只读展示") ||
		!strings.Contains(string(html), "关系图") ||
		!strings.Contains(string(html), "语义评审") ||
		!strings.Contains(string(html), "reviewPanelHTML") ||
		!strings.Contains(string(html), "graphLayout") ||
		strings.Contains(string(html), "commitSha") ||
		strings.Contains(string(html), "业务注释") ||
		strings.Contains(string(html), "功能说明") {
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
	if len(data.Annotations) != 1 || len(data.Snippets) != 1 ||
		data.Snippets[0].FilePath != "src/order.go" ||
		len(data.Snippets[0].Logics) != 1 ||
		data.Snippets[0].Logics[0].LogicID != logic.ID ||
		!strings.Contains(data.Snippets[0].CodeText, "amount <= 0") ||
		len(data.Checks) != 1 || data.Checks[0].Status != snippets.CheckFresh ||
		len(data.Reviews) != 1 || !data.Reviews[0].Valid ||
		data.Reviews[0].Verdict != reviews.VerdictConsistent {
		t.Fatalf("unexpected API data: %#v", data)
	}

	if err := os.WriteFile(filepath.Join(root, "src", "order.go"),
		[]byte("if amount < 0 {\n    return error\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	response, err = http.Get(server.URL + "/api/data")
	if err != nil {
		t.Fatal(err)
	}
	var staleData payload
	if err := json.NewDecoder(response.Body).Decode(&staleData); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if len(staleData.Checks) != 1 || staleData.Checks[0].Status != snippets.CheckChanged ||
		len(staleData.Reviews) != 1 || staleData.Reviews[0].Valid {
		t.Fatalf("API did not expose drift and stale review: %#v", staleData)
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
