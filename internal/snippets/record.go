package snippets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
)

type Result struct {
	Snippet       Snippet
	Created       bool
	AddedFeatures []FeatureLink
	Skipped       int
}

func normalizeFilePath(root, raw string) (abs, rel string, err error) {
	path := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if path == "" {
		return "", "", errors.New("--file 不能为空")
	}
	if strings.HasPrefix(path, "/") || (len(path) >= 2 && path[1] == ':' && path[0] != 0) {
		return "", "", fmt.Errorf("--file 必须是工作区相对路径：%s", raw)
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return "", "", fmt.Errorf("--file 含控制字符：%s", raw)
		}
	}
	for strings.HasPrefix(path, "./") {
		path = strings.TrimPrefix(path, "./")
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", "", fmt.Errorf("--file 路径不合法：%s", raw)
		}
	}
	if parts[0] == annotations.StoreDir {
		return "", "", fmt.Errorf("不能把 %s 内部文件当作代码片段：%s", annotations.StoreDir, raw)
	}
	rel = strings.Join(parts, "/")
	abs = filepath.Join(root, filepath.FromSlash(rel))
	return abs, rel, nil
}

func sliceCodeLines(data []byte, startLine, endLine int) (string, error) {
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", errors.New("文件不是可读取的文本代码（二进制或不支持的编码）")
	}
	text := string(data)
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return "", errors.New("文件是空的")
	}
	if startLine < 1 || endLine < startLine {
		return "", fmt.Errorf("行范围不合法：%d-%d", startLine, endLine)
	}
	if endLine > len(lines) {
		return "", fmt.Errorf("行范围超出文件：文件只有 %d 行，请求 %d-%d", len(lines), startLine, endLine)
	}
	code := strings.Join(lines[startLine-1:endLine], "\n")
	if strings.TrimSpace(code) == "" {
		return "", errors.New("选中的代码片段为空，不能入库")
	}
	return code, nil
}

func languageOf(rel string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(rel)), ".")
	if ext == "" {
		return "text"
	}
	return ext
}

func validateFeatureReferences(root string, ids []string) error {
	annotationDoc, err := annotations.Load(root)
	if err != nil {
		if errors.Is(err, annotations.ErrNotInitialized) {
			return errors.New("注释库尚未初始化，请先 dieci init 并写功能说明")
		}
		return err
	}
	byID := make(map[string]annotations.Annotation, len(annotationDoc.Annotations))
	for _, annotation := range annotationDoc.Annotations {
		byID[annotation.ID] = annotation
	}
	for _, id := range ids {
		annotation, ok := byID[id]
		if !ok {
			return fmt.Errorf("功能说明不存在：%s", id)
		}
		if !annotations.IsFeature(annotation.Kind) {
			return fmt.Errorf("代码片段只能关联 kind=feature 的功能说明：%s 是 %s", id, annotation.Kind)
		}
		if annotation.Status != "active" {
			return fmt.Errorf("功能说明不是 active 状态：%s（%s）", id, annotation.Status)
		}
	}
	return nil
}

// Record 读取工作区文件的实际行范围，保存代码原文；不依赖 Git，不读取 commit。
func Record(root string, input Input) (Result, error) {
	if len(input.FeatureIDs) == 0 {
		return Result{}, errors.New("至少需要一个 --feature 功能说明 ID")
	}
	features := make([]string, 0, len(input.FeatureIDs))
	seen := map[string]bool{}
	for _, raw := range input.FeatureIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			return Result{}, errors.New("--feature 不能为空")
		}
		if seen[id] {
			return Result{}, fmt.Errorf("重复的 --feature：%s", id)
		}
		seen[id] = true
		features = append(features, id)
	}
	relation := strings.TrimSpace(input.Relation)
	if relation == "" {
		relation = "implements"
	}
	if !IsRelation(relation) {
		return Result{}, fmt.Errorf("--relation 只能是：%s", strings.Join(RelationNames(), " / "))
	}
	if err := validateFeatureReferences(root, features); err != nil {
		return Result{}, err
	}
	abs, rel, err := normalizeFilePath(root, input.FilePath)
	if err != nil {
		return Result{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Result{}, fmt.Errorf("文件不存在：%s", rel)
		}
		return Result{}, err
	}
	if !info.Mode().IsRegular() {
		return Result{}, fmt.Errorf("不是普通文件：%s", rel)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return Result{}, fmt.Errorf("读取文件失败：%s（%w）", rel, err)
	}
	codeText, err := sliceCodeLines(data, input.StartLine, input.EndLine)
	if err != nil {
		return Result{}, fmt.Errorf("%s：%w", rel, err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	sum := sha256.Sum256([]byte(codeText))
	links := make([]FeatureLink, 0, len(features))
	for _, id := range features {
		links = append(links, FeatureLink{AnnotationID: id, Relation: relation, CreatedAt: now})
	}
	snippet := Snippet{
		FilePath: rel, Language: languageOf(rel),
		StartLine: input.StartLine, EndLine: input.EndLine,
		CodeText: codeText, CodeHash: hex.EncodeToString(sum[:]),
		CapturedAt: now, Features: links,
	}
	saved, created, addedLinks, skipped, err := Append(root, snippet)
	if err != nil {
		return Result{}, err
	}
	return Result{Snippet: saved, Created: created, AddedFeatures: addedLinks, Skipped: skipped}, nil
}
