package reviewapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Mydogsname/dieci-compiler/internal/comments"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/upreviews"
)

const (
	MaxBodyBytes = 8 << 20
	ReviewPath   = ".dieci/reviews.json"
	UpReviewPath = ".dieci/up-reviews.json"
)

type promptResponse struct {
	OK     bool            `json:"ok"`
	Prompt *reviews.Prompt `json:"prompt,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type reviewResponse struct {
	OK     bool            `json:"ok"`
	Review *reviews.Review `json:"review,omitempty"`
	Path   string          `json:"path,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type commentInput struct {
	LogicID string `json:"logicId"`
	Text    string `json:"text"`
}

type commentResponse struct {
	OK      bool                 `json:"ok"`
	Comment *comments.Annotation `json:"comment,omitempty"`
	Error   string               `json:"error,omitempty"`
}

type upReviewInput struct {
	LogicID   string `json:"logicId"`
	CommentID string `json:"commentId"`
	Result    string `json:"result"`
}

type upReviewResponse struct {
	OK     bool              `json:"ok"`
	Review *upreviews.Review `json:"review,omitempty"`
	Path   string            `json:"path,omitempty"`
	Error  string            `json:"error,omitempty"`
}

type errorResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// NewHandler 只开放评审输入、注释写入、向下评审和向上评审，不暴露代码写入、评审历史或源码读取。
func NewHandler(root, token, reviewerName string) (http.Handler, error) {
	token = strings.TrimSpace(token)
	reviewerName = strings.TrimSpace(reviewerName)
	if token == "" {
		return nil, errors.New("评审 API 必须设置访问令牌")
	}
	if reviewerName == "" {
		return nil, errors.New("评审人名称不能为空")
	}
	if utf8.RuneCountInString(reviewerName) > 200 {
		return nil, errors.New("评审人名称太长（最多 200 字符）")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/review/prompt", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		if !authorized(r, token) {
			unauthorized(w)
			return
		}
		logicID := strings.TrimSpace(r.URL.Query().Get("logic"))
		if logicID == "" {
			writeError(w, http.StatusBadRequest, "缺少 logic 参数")
			return
		}
		prompt, err := reviews.BuildPrompt(root, logicID)
		if err != nil {
			writeError(w, promptErrorStatus(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, promptResponse{OK: true, Prompt: &prompt})
	})

	mux.HandleFunc("/api/review", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		if !authorized(r, token) {
			unauthorized(w)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		var input reviews.Input
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "评审 JSON 无效："+err.Error())
			return
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			writeError(w, http.StatusBadRequest, "评审 JSON 后有多余内容")
			return
		}
		input.Reviewer = reviews.Reviewer{Type: reviews.ReviewerAI, Name: reviewerName}
		review, err := reviews.Add(root, input)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, reviewResponse{OK: true, Review: &review, Path: ReviewPath})
	})

	mux.HandleFunc("/api/comment", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		if !authorized(r, token) {
			unauthorized(w)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		var input commentInput
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "注释 JSON 无效："+err.Error())
			return
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			writeError(w, http.StatusBadRequest, "注释 JSON 后有多余内容")
			return
		}
		comment, err := comments.Create(root, comments.CreateInput{LogicID: input.LogicID, Text: input.Text})
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, commentResponse{OK: true, Comment: &comment})
	})

	mux.HandleFunc("/api/review/up", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		if !authorized(r, token) {
			unauthorized(w)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		var input upReviewInput
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "向上评审 JSON 无效："+err.Error())
			return
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			writeError(w, http.StatusBadRequest, "向上评审 JSON 后有多余内容")
			return
		}
		review, err := upreviews.Create(root, upreviews.Input{
			LogicID: input.LogicID, CommentID: input.CommentID, Result: input.Result,
		}, reviewerName)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, upReviewResponse{OK: true, Review: &review, Path: UpReviewPath})
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "未知接口")
	})
	return mux, nil
}

func promptErrorStatus(err error) int {
	if strings.Contains(err.Error(), "代码逻辑不存在") {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

func authorized(r *http.Request, token string) bool {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	provided := strings.TrimSpace(header[len(prefix):])
	return subtle.ConstantTimeCompare([]byte(provided), []byte(token)) == 1
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="dieci review api"`)
	writeError(w, http.StatusUnauthorized, "未授权")
}

func methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	writeError(w, http.StatusMethodNotAllowed, "只支持 "+allowed)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{OK: false, Error: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

func GenerateToken() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("生成评审 API 访问令牌失败：%w", err)
	}
	return hex.EncodeToString(buffer), nil
}

func ValidateLoopbackAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("监听地址必须为 host:port，例如 127.0.0.1:4175：%w", err)
	}
	if strings.TrimSpace(port) == "" {
		return errors.New("监听地址必须包含端口")
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("评审 API 只能绑定本机回环地址（127.0.0.1、::1 或 localhost）")
	}
	return nil
}
