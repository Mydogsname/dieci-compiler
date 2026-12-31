package webui

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/comments"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
)

//go:embed index.html
var indexHTML []byte

type payload struct {
	GeneratedAt   string                   `json:"generatedAt"`
	Annotations   []annotations.Annotation `json:"annotations"`
	Snippets      []snippets.Snippet       `json:"snippets"`
	Reviews       []reviews.State          `json:"reviews"`
	Checks        []snippets.Check         `json:"checks"`
	Comments      []comments.Annotation    `json:"comments"`
	CommentStats  []CommentStat            `json:"commentStats"`
	CodeCharTotal int                      `json:"codeCharTotal"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

// ValidateListenAddr 只允许本机回环地址；这个界面没有认证，不能暴露到网络。
func ValidateListenAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("监听地址必须为 host:port，例如 127.0.0.1:4173：%w", err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("只读界面只能绑定本机回环地址（127.0.0.1、::1 或 localhost）")
	}
	return nil
}

func Handler(root string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/data", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 GET"})
			return
		}
		doc, err := annotations.Load(root)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, annotations.ErrNotInitialized) {
				status = http.StatusNotFound
			}
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		snippetDoc, err := snippets.Load(root)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		reviewStates, err := reviews.ListStates(root, "")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		commentDoc, err := comments.Load(root)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		checks := snippets.CheckSnippets(root, snippetDoc.Snippets)
		commentStats, codeCharTotal, err := ComputeCommentStats(root, commentDoc.Comments, snippetDoc.Snippets, checks)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, payload{
			GeneratedAt:   time.Now().UTC().Format(time.RFC3339Nano),
			Annotations:   doc.Annotations,
			Snippets:      snippetDoc.Snippets,
			Reviews:       reviewStates,
			Checks:        checks,
			Comments:      commentDoc.Comments,
			CommentStats:  commentStats,
			CodeCharTotal: codeCharTotal,
		})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	})
	return mux
}
