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
	"github.com/Mydogsname/dieci-compiler/internal/comments"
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
		!strings.Contains(string(html), "业务注释") ||
		!strings.Contains(string(html), "实现字符占比") ||
		!strings.Contains(string(html), "去除公共代码") ||
		!strings.Contains(string(html), "removeCommon") ||
		strings.Contains(string(html), "commitSha") ||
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
		data.Reviews[0].Verdict != reviews.VerdictConsistent ||
		len(data.Comments) != 0 || len(data.CommentStats) != 0 || data.CodeCharTotal <= 0 {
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

func TestHandlerExposesBusinessCommentsAndCharacterShare(t *testing.T) {
	root := t.TempDir()
	firstLogic, err := annotations.Add(root, annotations.AddInput{
		Title: "第一条逻辑", Statement: "读取订单金额。",
	})
	if err != nil {
		t.Fatal(err)
	}
	secondLogic, err := annotations.Add(root, annotations.AddInput{
		Title: "第二条逻辑", Statement: "写回订单结果。",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "order.go"),
		[]byte("alpha\nbeta\ngamma\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{firstLogic.ID}, FilePath: "src/order.go",
		StartLine: 1, EndLine: 2, Relation: "implements",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := snippets.Record(root, snippets.Input{
		LogicIDs: []string{secondLogic.ID}, FilePath: "src/order.go",
		StartLine: 2, EndLine: 2, Relation: "implements",
	}); err != nil {
		t.Fatal(err)
	}
	firstComment, err := comments.Create(root, comments.CreateInput{
		LogicID: firstLogic.ID, Text: "金额必须大于零。",
	})
	if err != nil {
		t.Fatal(err)
	}
	secondComment, err := comments.Create(root, comments.CreateInput{
		LogicID: secondLogic.ID, Text: "结果必须写回。",
	})
	if err != nil {
		t.Fatal(err)
	}
	storeBefore, err := os.ReadFile(comments.StorePath(root))
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(Handler(root))
	defer server.Close()
	fetch := func() payload {
		response, err := http.Get(server.URL + "/api/data")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(response.Body)
			t.Fatalf("unexpected API response: %d %s", response.StatusCode, body)
		}
		var data payload
		if err := json.NewDecoder(response.Body).Decode(&data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	first := fetch()
	if len(first.Comments) != 2 || len(first.CommentStats) != 2 || first.CodeCharTotal != 14 {
		t.Fatalf("unexpected comment payload: %#v", first)
	}
	byComment := commentStatsByID(t, first.CommentStats)
	statFirst := byComment[firstComment.ID]
	statSecond := byComment[secondComment.ID]
	if statFirst.IncludedChars != 9 || statFirst.ExclusiveChars != 5 || statFirst.CommonChars != 4 ||
		statSecond.IncludedChars != 4 || statSecond.ExclusiveChars != 0 || statSecond.CommonChars != 4 {
		t.Fatalf("unexpected comment stats: %#v %#v", statFirst, statSecond)
	}
	if statFirst.IncludedPercent == statFirst.ExclusivePercent || statFirst.ExclusivePercent <= 0 {
		t.Fatalf("toggle needs both inclusive and exclusive percents: %#v", statFirst)
	}

	response, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	html, _ := io.ReadAll(response.Body)
	response.Body.Close()
	page := string(html)
	if response.StatusCode != http.StatusOK || !strings.Contains(page, "业务注释") ||
		!strings.Contains(page, "实现字符占比") ||
		!strings.Contains(page, "去除公共代码") ||
		!strings.Contains(page, "id=\"removeCommon\"") ||
		!strings.Contains(page, "state.removeCommon = event.target.checked") ||
		!strings.Contains(page, "只影响当前选中的业务注释") {
		t.Fatalf("comment page markers missing: %d", response.StatusCode)
	}

	second := fetch()
	if len(second.Comments) != len(first.Comments) ||
		len(second.CommentStats) != len(first.CommentStats) ||
		second.CodeCharTotal != first.CodeCharTotal {
		t.Fatalf("repeated requests changed stats: %#v", second)
	}
	for i := range first.Comments {
		if first.Comments[i].ID != second.Comments[i].ID ||
			first.CommentStats[i] != second.CommentStats[i] {
			t.Fatalf("comment stats changed between reads: %#v vs %#v", first.CommentStats, second.CommentStats)
		}
	}
	storeAfter, err := os.ReadFile(comments.StorePath(root))
	if err != nil {
		t.Fatal(err)
	}
	if string(storeAfter) != string(storeBefore) {
		t.Fatalf("read-only stats request modified comments.json")
	}
	for _, marker := range []string{"Percent", "percent", "includedChars", "exclusiveChars", "commentStats", "codeCharTotal"} {
		if strings.Contains(string(storeAfter), marker) {
			t.Fatalf("comments.json must not persist computed stats: found %q", marker)
		}
	}
}

func TestCommentToggleDefaultsToIncludedAndOnlyAffectsSelected(t *testing.T) {
	page := string(indexHTML)
	markers := []string{
		"removeCommon: false",
		"const exclusive = Boolean(state.removeCommon);",
		`id="removeCommon"${exclusive ? ' checked' : ''}`,
		"state.removeCommon = event.target.checked;",
		"renderCommentDetail();",
		"fmtPercent(stat?.includedPercent || 0)",
		"只影响当前选中的业务注释",
		"if (state.selectedComment !== row.dataset.commentId) state.removeCommon = false;",
	}
	for _, marker := range markers {
		if !strings.Contains(page, marker) {
			t.Fatalf("comment toggle marker missing: %s", marker)
		}
	}
}
