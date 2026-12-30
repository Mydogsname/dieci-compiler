package reviewapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
)

const sampleCode = "package order\n\nfunc validate(amount int) bool {\n\treturn amount > 0\n}\n"

func setupAPIProject(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	logic, err := annotations.Add(root, annotations.AddInput{
		Title: "校验订单金额", Statement: "金额大于零时返回 true，否则返回 false。",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "order.go"), []byte(sampleCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{logic.ID}, FilePath: "src/order.go", StartLine: 3, EndLine: 5,
	}); err != nil {
		t.Fatal(err)
	}
	return root, logic.ID
}

func apiRequest(t *testing.T, method, target, token, body string) (int, []byte, http.Header) {
	t.Helper()
	request, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, data, response.Header
}

func TestReviewAPIExposesOnlyReviewCapabilities(t *testing.T) {
	root, logicID := setupAPIProject(t)
	handler, err := NewHandler(root, "secret-token", "review-api-test")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	promptURL := server.URL + "/api/review/prompt?logic=" + url.QueryEscape(logicID)
	status, body, header := apiRequest(t, http.MethodGet, promptURL, "", "")
	if status != http.StatusUnauthorized || header.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing token status=%d header=%v body=%s", status, header, body)
	}
	status, body, _ = apiRequest(t, http.MethodGet, promptURL, "wrong-token", "")
	if status != http.StatusUnauthorized {
		t.Fatalf("wrong token status=%d body=%s", status, body)
	}

	status, body, header = apiRequest(t, http.MethodGet, promptURL, "secret-token", "")
	if status != http.StatusOK || header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("prompt status=%d header=%v body=%s", status, header, body)
	}
	var promptEnvelope promptResponse
	if err := json.Unmarshal(body, &promptEnvelope); err != nil {
		t.Fatal(err)
	}
	if !promptEnvelope.OK || promptEnvelope.Prompt == nil ||
		promptEnvelope.Prompt.Logic.ID != logicID ||
		len(promptEnvelope.Prompt.Snippets) != 1 {
		t.Fatalf("unexpected prompt response: %s", body)
	}
	prompt := promptEnvelope.Prompt
	input := reviews.Input{
		Direction: prompt.Direction,
		LogicID:   prompt.Logic.ID,
		LogicHash: prompt.Logic.LogicHash,
		Targets: []reviews.Target{{
			SnippetID: prompt.Snippets[0].SnippetID, CodeHash: prompt.Snippets[0].CodeHash,
		}},
		Reviewer: reviews.Reviewer{Type: reviews.ReviewerHuman, Name: "client-supplied"},
		Claims: []reviews.ClaimInput{{
			Text: "金额大于零时返回 true。", Status: reviews.ClaimSupported,
			Evidence: []reviews.EvidenceInput{{
				SnippetID: prompt.Snippets[0].SnippetID, StartLine: 4, EndLine: 4,
			}},
		}},
	}
	reviewJSON, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	status, body, _ = apiRequest(t, http.MethodPost, server.URL+"/api/review", "secret-token", string(reviewJSON))
	if status != http.StatusOK {
		t.Fatalf("submit status=%d body=%s", status, body)
	}
	var result reviewResponse
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Review == nil || result.Review.Verdict != reviews.VerdictConsistent ||
		result.Review.Reviewer.Type != reviews.ReviewerAI ||
		result.Review.Reviewer.Name != "review-api-test" || result.Path != ReviewPath {
		t.Fatalf("unexpected review response: %s", body)
	}
	states, err := reviews.ListStates(root, logicID)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || !states[0].Valid {
		t.Fatalf("submitted review is not valid: %#v", states)
	}

	status, _, _ = apiRequest(t, http.MethodPost, promptURL, "secret-token", "{}")
	if status != http.StatusMethodNotAllowed {
		t.Fatalf("POST prompt status=%d", status)
	}
	status, _, _ = apiRequest(t, http.MethodGet, server.URL+"/api/review", "secret-token", "")
	if status != http.StatusMethodNotAllowed {
		t.Fatalf("GET review status=%d", status)
	}
	status, _, _ = apiRequest(t, http.MethodGet, server.URL+"/api/review/list", "secret-token", "")
	if status != http.StatusNotFound {
		t.Fatalf("review list endpoint status=%d", status)
	}
	status, _, _ = apiRequest(t, http.MethodPost, server.URL+"/api/annotate", "secret-token", "{}")
	if status != http.StatusNotFound {
		t.Fatalf("annotation endpoint status=%d", status)
	}
	status, _, _ = apiRequest(t, http.MethodGet, server.URL+"/api/review/prompt", "secret-token", "")
	if status != http.StatusBadRequest {
		t.Fatalf("missing logic status=%d", status)
	}
	status, _, _ = apiRequest(t, http.MethodGet, server.URL+"/api/review/prompt?logic=ann-missing", "secret-token", "")
	if status != http.StatusNotFound {
		t.Fatalf("missing logic ID status=%d", status)
	}
}

func TestReviewAPIRejectsInvalidJSONAndOversizedBody(t *testing.T) {
	root, _ := setupAPIProject(t)
	handler, err := NewHandler(root, "token", "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	status, _, _ := apiRequest(t, http.MethodPost, server.URL+"/api/review", "token", "{")
	if status != http.StatusBadRequest {
		t.Fatalf("invalid JSON status=%d", status)
	}
	status, _, _ = apiRequest(t, http.MethodPost, server.URL+"/api/review", "token", "{} {}")
	if status != http.StatusBadRequest {
		t.Fatalf("trailing JSON status=%d", status)
	}
	status, _, _ = apiRequest(t, http.MethodPost, server.URL+"/api/review", "", "{}")
	if status != http.StatusUnauthorized {
		t.Fatalf("missing token submission status=%d", status)
	}
	tooLarge := bytes.Repeat([]byte("a"), MaxBodyBytes+1)
	status, _, _ = apiRequest(t, http.MethodPost, server.URL+"/api/review", "token", string(tooLarge))
	if status != http.StatusBadRequest {
		t.Fatalf("oversized body status=%d", status)
	}
}

func TestHandlerConfiguration(t *testing.T) {
	root := t.TempDir()
	if _, err := NewHandler(root, "", "reviewer"); err == nil {
		t.Fatal("empty token accepted")
	}
	if _, err := NewHandler(root, "token", "  "); err == nil {
		t.Fatal("empty reviewer accepted")
	}
	if _, err := NewHandler(root, "token", strings.Repeat("x", 201)); err == nil {
		t.Fatal("long reviewer accepted")
	}
}

func TestGenerateToken(t *testing.T) {
	first, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 || len(second) != 64 || first == second {
		t.Fatalf("unexpected tokens: %q %q", first, second)
	}
}

func TestValidateLoopbackAddr(t *testing.T) {
	good := []string{"127.0.0.1:4175", "localhost:4175", "[::1]:4175", "127.0.0.1:0"}
	for _, addr := range good {
		if err := ValidateLoopbackAddr(addr); err != nil {
			t.Fatalf("%s should be allowed: %v", addr, err)
		}
	}
	bad := []string{"0.0.0.0:4175", "192.168.1.2:4175", ":4175", "127.0.0.1", "http://127.0.0.1", "127.0.0.1:"}
	for _, addr := range bad {
		if err := ValidateLoopbackAddr(addr); err == nil {
			t.Fatalf("%s should be rejected", addr)
		}
	}
}
