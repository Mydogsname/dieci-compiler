package snippets

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
)

func readDocument(path string) (*Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc Document
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("代码片段库不是合法 JSON：%w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("代码片段库 JSON 后有多余内容")
	}
	if err := validateDocument(&doc); err != nil {
		return nil, fmt.Errorf("代码片段库结构无效：%w", err)
	}
	return &doc, nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "snippets-*.tmp")
	if err != nil {
		return err
	}
	name := temp.Name()
	cleanup := func() {
		temp.Close()
		os.Remove(name)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := temp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

func withLock(root string, fn func() error) error {
	dir := filepath.Join(root, StoreDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	lockPath := filepath.Join(dir, "snippets.lock")
	deadline := time.Now().Add(5 * time.Second)
	for {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(file, "%d %s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339Nano))
			if closeErr := file.Close(); closeErr != nil {
				os.Remove(lockPath)
				return closeErr
			}
			defer os.Remove(lockPath)
			return fn()
		}
		if !errors.Is(err, os.ErrExist) && !errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("无法获取代码片段写入锁：%w", err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 2*time.Minute {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("写入超时：另一个 dieci 进程正在修改代码片段库")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func newID(existing map[string]bool) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		random := make([]byte, 6)
		if _, err := rand.Read(random); err != nil {
			return "", fmt.Errorf("生成代码片段 ID 失败：%w", err)
		}
		id := "snip-" + hex.EncodeToString(random)
		if !existing[id] {
			return id, nil
		}
	}
	return "", errors.New("生成唯一代码片段 ID 失败")
}

// Load 读取代码片段库并核对每条关系都指向真实的 feature 注释。
func Load(root string) (*Document, error) {
	path := StorePath(root)
	doc, err := readDocument(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Document{SchemaVersion: SchemaVersion, Snippets: []Snippet{}}, nil
	}
	if err != nil {
		return nil, err
	}
	annotationDoc, err := annotations.Load(root)
	if err != nil {
		return nil, fmt.Errorf("代码片段库存在但注释库不可读：%w", err)
	}
	byID := make(map[string]annotations.Annotation, len(annotationDoc.Annotations))
	for _, annotation := range annotationDoc.Annotations {
		byID[annotation.ID] = annotation
	}
	for _, snippet := range doc.Snippets {
		for _, link := range snippet.Features {
			annotation, ok := byID[link.AnnotationID]
			if !ok {
				return nil, fmt.Errorf("代码片段 %s 关联的功能说明不存在：%s", snippet.ID, link.AnnotationID)
			}
			if !annotations.IsFeature(annotation.Kind) {
				return nil, fmt.Errorf("代码片段 %s 只能关联 kind=feature 的功能说明，%s 是 %s", snippet.ID, annotation.ID, annotation.Kind)
			}
		}
	}
	return doc, nil
}

// Append 在锁内合并同一代码范围：相同文件/行范围/内容哈希复用已有片段，只补新的功能关系。
func Append(root string, snippet Snippet) (Snippet, bool, []FeatureLink, int, error) {
	if err := validateSnippetContent(snippet); err != nil {
		return Snippet{}, false, nil, 0, err
	}
	featureIDs := make([]string, 0, len(snippet.Features))
	for _, feature := range snippet.Features {
		featureIDs = append(featureIDs, feature.AnnotationID)
	}
	if err := validateFeatureReferences(root, featureIDs); err != nil {
		return Snippet{}, false, nil, 0, err
	}
	path := StorePath(root)
	var result Snippet
	var created bool
	var addedLinks []FeatureLink
	skipped := 0
	err := withLock(root, func() error {
		doc, readErr := readDocument(path)
		if errors.Is(readErr, os.ErrNotExist) {
			doc = &Document{SchemaVersion: SchemaVersion, Snippets: []Snippet{}}
		} else if readErr != nil {
			return readErr
		}
		existingIDs := make(map[string]bool, len(doc.Snippets))
		for _, existing := range doc.Snippets {
			existingIDs[existing.ID] = true
		}
		for i := range doc.Snippets {
			existing := &doc.Snippets[i]
			if existing.FilePath != snippet.FilePath || existing.StartLine != snippet.StartLine ||
				existing.EndLine != snippet.EndLine || existing.CodeHash != snippet.CodeHash {
				continue
			}
			present := map[string]bool{}
			for _, feature := range existing.Features {
				present[feature.AnnotationID] = true
			}
			for _, feature := range snippet.Features {
				if present[feature.AnnotationID] {
					skipped++
					continue
				}
				existing.Features = append(existing.Features, feature)
				present[feature.AnnotationID] = true
				addedLinks = append(addedLinks, feature)
			}
			result = *existing
			created = false
			if len(addedLinks) == 0 {
				return nil
			}
			data, err := json.MarshalIndent(doc, "", "  ")
			if err != nil {
				return err
			}
			if err := validateDocument(doc); err != nil {
				return err
			}
			if err := writeAtomic(path, append(data, '\n')); err != nil {
				return err
			}
			return verifyWritten(path, result.ID, addedLinks)
		}
		id, err := newID(existingIDs)
		if err != nil {
			return err
		}
		result = snippet
		result.ID = id
		doc.Snippets = append(doc.Snippets, result)
		created = true
		addedLinks = append(addedLinks, result.Features...)
		if err := validateDocument(doc); err != nil {
			return err
		}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		if err := writeAtomic(path, append(data, '\n')); err != nil {
			return err
		}
		return verifyWritten(path, result.ID, addedLinks)
	})
	if err != nil {
		return Snippet{}, false, nil, 0, err
	}
	return result, created, addedLinks, skipped, nil
}

func verifyWritten(path, snippetID string, links []FeatureLink) error {
	doc, err := readDocument(path)
	if err != nil {
		return fmt.Errorf("写入后复核失败：%w", err)
	}
	for _, snippet := range doc.Snippets {
		if snippet.ID != snippetID {
			continue
		}
		for _, link := range links {
			found := false
			for _, existing := range snippet.Features {
				if existing.AnnotationID == link.AnnotationID && existing.Relation == link.Relation {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("写入后复核失败：代码片段 %s 缺少功能说明 %s", snippetID, link.AnnotationID)
			}
		}
		return nil
	}
	return fmt.Errorf("写入后复核失败：代码片段 %s 不存在", snippetID)
}
