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
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/comments"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
	"github.com/Mydogsname/dieci-compiler/internal/upreviews"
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

func writeLogicStatus(t *testing.T, root, logicID, status string) {
	t.Helper()
	doc, err := annotations.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for i := range doc.Annotations {
		if doc.Annotations[i].ID == logicID {
			doc.Annotations[i].Status = status
			found = true
		}
	}
	if !found {
		t.Fatalf("logic %s not found", logicID)
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(annotations.StorePath(root), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCommentAndUpReviewAPI(t *testing.T) {
	root, logicID := setupAPIProject(t)
	handler, err := NewHandler(root, "secret-token", "review-api-test")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	commentURL := server.URL + "/api/comment"
	upURL := server.URL + "/api/review/up"

	// 鉴权与方法检查。
	for _, target := range []string{commentURL, upURL} {
		status, _, _ := apiRequest(t, http.MethodPost, target, "", `{}`)
		if status != http.StatusUnauthorized {
			t.Fatalf("%s missing token status=%d", target, status)
		}
		status, _, _ = apiRequest(t, http.MethodPost, target, "wrong-token", `{}`)
		if status != http.StatusUnauthorized {
			t.Fatalf("%s wrong token status=%d", target, status)
		}
		status, _, header := apiRequest(t, http.MethodGet, target, "secret-token", "")
		if status != http.StatusMethodNotAllowed || header.Get("Allow") != http.MethodPost {
			t.Fatalf("%s GET status=%d allow=%q", target, status, header.Get("Allow"))
		}
	}

	// 注释接口的 JSON 与参数校验。
	for _, body := range []string{"{", `{"logicId":"` + logicID + `","text":"x"} {}`} {
		if status, _, _ := apiRequest(t, http.MethodPost, commentURL, "secret-token", body); status != http.StatusBadRequest {
			t.Fatalf("invalid comment JSON status=%d body=%s", status, body)
		}
	}
	unknownComment := `{"logicId":"` + logicID + `","text":"x","reviewer":{"type":"ai","name":"client"}}`
	if status, _, _ := apiRequest(t, http.MethodPost, commentURL, "secret-token", unknownComment); status != http.StatusBadRequest {
		t.Fatalf("unknown comment field status=%d", status)
	}
	if status, _, _ := apiRequest(t, http.MethodPost, commentURL, "secret-token", `{"text":"x"}`); status != http.StatusBadRequest {
		t.Fatalf("missing logicId status=%d", status)
	}
	if status, _, _ := apiRequest(t, http.MethodPost, commentURL, "secret-token", `{"logicId":"ann-missing","text":"x"}`); status != http.StatusBadRequest {
		t.Fatalf("missing logic status=%d", status)
	}
	tooLongText, err := json.Marshal(map[string]string{
		"logicId": logicID, "text": strings.Repeat("字", comments.MaxTextLength+1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if status, _, _ := apiRequest(t, http.MethodPost, commentURL, "secret-token", string(tooLongText)); status != http.StatusBadRequest {
		t.Fatalf("too long comment text status=%d", status)
	}

	// 成功写注释，检查响应 JSON 的顶层字段和完整注释记录。
	status, body, _ := apiRequest(t, http.MethodPost, commentURL, "secret-token",
		`{"logicId":"`+logicID+`","text":"金额必须大于零。"}`)
	if status != http.StatusOK {
		t.Fatalf("create comment status=%d body=%s", status, body)
	}
	var commentEnvelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &commentEnvelope); err != nil {
		t.Fatal(err)
	}
	if len(commentEnvelope) != 2 || commentEnvelope["ok"] == nil || commentEnvelope["comment"] == nil {
		t.Fatalf("unexpected comment response shape: %s", body)
	}
	var created comments.Annotation
	if err := json.Unmarshal(commentEnvelope["comment"], &created); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.ID, "cmt-") || len(created.ID) != len("cmt-")+12 ||
		created.LogicID != logicID || created.Text != "金额必须大于零。" {
		t.Fatalf("unexpected created comment: %#v", created)
	}
	if _, err := time.Parse(time.RFC3339Nano, created.CreatedAt); err != nil {
		t.Fatalf("createdAt invalid: %v", err)
	}
	storedComments, err := comments.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(storedComments.Comments) != 1 || storedComments.Comments[0].ID != created.ID {
		t.Fatalf("comment not persisted: %#v", storedComments)
	}

	// 空字符串注释合法。
	status, body, _ = apiRequest(t, http.MethodPost, commentURL, "secret-token",
		`{"logicId":"`+logicID+`","text":""}`)
	if status != http.StatusOK {
		t.Fatalf("empty comment status=%d body=%s", status, body)
	}
	var emptyEnvelope commentResponse
	if err := json.Unmarshal(body, &emptyEnvelope); err != nil {
		t.Fatal(err)
	}
	if !emptyEnvelope.OK || emptyEnvelope.Comment == nil || emptyEnvelope.Comment.Text != "" {
		t.Fatalf("unexpected empty comment response: %s", body)
	}

	// 注释写入不能创建或修改向下评审库。
	if _, err := os.Stat(reviews.StorePath(root)); !os.IsNotExist(err) {
		t.Fatalf("comment endpoint touched reviews.json: %v", err)
	}

	// 向上评审接口的 JSON 与参数校验。
	for _, body := range []string{"{", `{"logicId":"` + logicID + `","commentId":"` + created.ID + `","result":"consistent"} {}`} {
		if status, _, _ := apiRequest(t, http.MethodPost, upURL, "secret-token", body); status != http.StatusBadRequest {
			t.Fatalf("invalid up review JSON status=%d body=%s", status, body)
		}
	}
	for _, body := range []string{
		`{"logicId":"` + logicID + `","commentId":"` + created.ID + `","result":"consistent","reviewer":{"type":"ai","name":"client"}}`,
		`{"commentId":"` + created.ID + `","result":"consistent"}`,
		`{"logicId":"` + logicID + `","result":"consistent"}`,
		`{"logicId":"` + logicID + `","commentId":"` + created.ID + `"}`,
	} {
		if status, _, _ := apiRequest(t, http.MethodPost, upURL, "secret-token", body); status != http.StatusBadRequest {
			t.Fatalf("invalid up review input status=%d body=%s", status, body)
		}
	}
	if status, _, _ := apiRequest(t, http.MethodPost, upURL, "secret-token",
		`{"logicId":"ann-missing","commentId":"`+created.ID+`","result":"consistent"}`); status != http.StatusBadRequest {
		t.Fatalf("missing logic status=%d", status)
	}
	if status, _, _ := apiRequest(t, http.MethodPost, upURL, "secret-token",
		`{"logicId":"`+logicID+`","commentId":"cmt-missing","result":"consistent"}`); status != http.StatusBadRequest {
		t.Fatalf("missing comment status=%d", status)
	}
	if status, _, _ := apiRequest(t, http.MethodPost, upURL, "secret-token",
		`{"logicId":"`+logicID+`","commentId":"`+created.ID+`","result":"maybe"}`); status != http.StatusBadRequest {
		t.Fatalf("invalid result status=%d", status)
	}

	// 注释必须属于请求里的代码逻辑。
	otherLogic, err := annotations.Add(root, annotations.AddInput{
		Title: "另一条逻辑", Statement: "另一条描述。",
	})
	if err != nil {
		t.Fatal(err)
	}
	otherComment, err := comments.Create(root, comments.CreateInput{LogicID: otherLogic.ID, Text: "另一条注释。"})
	if err != nil {
		t.Fatal(err)
	}
	if status, _, _ := apiRequest(t, http.MethodPost, upURL, "secret-token",
		`{"logicId":"`+logicID+`","commentId":"`+otherComment.ID+`","result":"consistent"}`); status != http.StatusBadRequest {
		t.Fatalf("comment of another logic status=%d", status)
	}

	// 成功提交向上评审。
	status, body, _ = apiRequest(t, http.MethodPost, upURL, "secret-token",
		`{"logicId":"`+logicID+`","commentId":"`+created.ID+`","result":"consistent"}`)
	if status != http.StatusOK {
		t.Fatalf("up review status=%d body=%s", status, body)
	}
	var upEnvelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &upEnvelope); err != nil {
		t.Fatal(err)
	}
	if len(upEnvelope) != 3 || upEnvelope["ok"] == nil || upEnvelope["review"] == nil || upEnvelope["path"] == nil {
		t.Fatalf("unexpected up review response shape: %s", body)
	}
	var upResult upReviewResponse
	if err := json.Unmarshal(body, &upResult); err != nil {
		t.Fatal(err)
	}
	if !upResult.OK || upResult.Path != UpReviewPath || upResult.Review == nil {
		t.Fatalf("unexpected up review response: %s", body)
	}
	up := upResult.Review
	logicDoc, err := annotations.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	logic, ok := annotations.Find(logicDoc.Annotations, logicID)
	if !ok {
		t.Fatal("logic disappeared")
	}
	if !strings.HasPrefix(up.ID, "urev-") || len(up.ID) != len("urev-")+12 ||
		up.Direction != upreviews.DirectionUp || up.LogicID != logicID ||
		up.LogicHash != reviews.LogicHash(logic) || up.CommentID != created.ID ||
		up.CommentHash != comments.ContentHash(created) || up.Result != reviews.VerdictConsistent ||
		up.Reviewer.Type != reviews.ReviewerAI || up.Reviewer.Name != "review-api-test" {
		t.Fatalf("unexpected up review record: %#v", up)
	}
	if _, err := time.Parse(time.RFC3339Nano, up.CreatedAt); err != nil {
		t.Fatalf("createdAt invalid: %v", err)
	}
	storedUps, err := upreviews.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(storedUps.Reviews) != 1 || storedUps.Reviews[0] != *up {
		t.Fatalf("up review not persisted: %#v", storedUps)
	}
	// 两个新接口都不会污染向下评审库。
	if _, err := os.Stat(reviews.StorePath(root)); !os.IsNotExist(err) {
		t.Fatalf("new endpoints touched reviews.json: %v", err)
	}
	// 旧评审接口仍然可用。
	status, body, _ = apiRequest(t, http.MethodGet,
		server.URL+"/api/review/prompt?logic="+url.QueryEscape(logicID), "secret-token", "")
	if status != http.StatusOK {
		t.Fatalf("existing prompt endpoint status=%d body=%s", status, body)
	}
	status, _, _ = apiRequest(t, http.MethodGet, server.URL+"/api/comments", "secret-token", "")
	if status != http.StatusNotFound {
		t.Fatalf("comments list endpoint status=%d", status)
	}
	status, _, _ = apiRequest(t, http.MethodGet, server.URL+"/api/review/up/list", "secret-token", "")
	if status != http.StatusNotFound {
		t.Fatalf("up review list endpoint status=%d", status)
	}

	// 非 active 的代码逻辑不能写注释，也不能提交向上评审。
	writeLogicStatus(t, root, logicID, "draft")
	if status, _, _ := apiRequest(t, http.MethodPost, commentURL, "secret-token",
		`{"logicId":"`+logicID+`","text":"x"}`); status != http.StatusBadRequest {
		t.Fatalf("draft logic comment status=%d", status)
	}
	if status, _, _ := apiRequest(t, http.MethodPost, upURL, "secret-token",
		`{"logicId":"`+logicID+`","commentId":"`+created.ID+`","result":"consistent"}`); status != http.StatusBadRequest {
		t.Fatalf("draft logic up review status=%d", status)
	}
}

func TestNewEndpointsRejectOversizedBody(t *testing.T) {
	root, _ := setupAPIProject(t)
	handler, err := NewHandler(root, "token", "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	tooLarge := bytes.Repeat([]byte("a"), MaxBodyBytes+1)
	for _, target := range []string{server.URL + "/api/comment", server.URL + "/api/review/up"} {
		if status, _, _ := apiRequest(t, http.MethodPost, target, "token", string(tooLarge)); status != http.StatusBadRequest {
			t.Fatalf("%s oversized body status=%d", target, status)
		}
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
