package bindings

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
	"strings"
	"time"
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
		return nil, fmt.Errorf("绑定库不是合法 JSON：%w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("绑定库 JSON 后有多余内容")
	}
	if err := validateDocument(&doc); err != nil {
		return nil, fmt.Errorf("绑定库结构无效：%w", err)
	}
	return &doc, nil
}

func writeAtomic(path string, doc *Document) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "bindings-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	cleanup := func() {
		temp.Close()
		os.Remove(tempName)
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
		os.Remove(tempName)
		return err
	}
	if err := os.Chmod(tempName, 0o644); err != nil {
		os.Remove(tempName)
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		os.Remove(tempName)
		return err
	}
	return nil
}

func withLock(root string, fn func() error) error {
	dir := filepath.Join(root, StoreDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	lockPath := filepath.Join(dir, "bindings.lock")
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
			return fmt.Errorf("无法获取绑定写入锁：%w", err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 2*time.Minute {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("写入超时：另一个 dieci 进程正在修改绑定关系")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Load 读取绑定库；不存在时返回空文档，方便尚无代码关系的项目查看注释。
func Load(root string) (*Document, error) {
	path := StorePath(root)
	doc, err := readDocument(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Document{SchemaVersion: SchemaVersion, Bindings: []Binding{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func newID(existing map[string]bool) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		random := make([]byte, 6)
		if _, err := rand.Read(random); err != nil {
			return "", fmt.Errorf("生成绑定 ID 失败：%w", err)
		}
		id := "bind-" + hex.EncodeToString(random)
		if !existing[id] {
			return id, nil
		}
	}
	return "", errors.New("生成唯一绑定 ID 失败")
}

// AddMany 在一个事务性写入里追加绑定；完全相同的 annotation/commit/path/relation 会幂等跳过。
func AddMany(root string, inputs []Input) ([]Binding, int, error) {
	if len(inputs) == 0 {
		return nil, 0, errors.New("至少需要一个代码文件")
	}
	normalized := make([]Input, len(inputs))
	for i, input := range inputs {
		value, err := normalizeInput(input)
		if err != nil {
			return nil, 0, err
		}
		normalized[i] = value
	}
	path := StorePath(root)
	var added []Binding
	skipped := 0
	err := withLock(root, func() error {
		doc, readErr := readDocument(path)
		if errors.Is(readErr, os.ErrNotExist) {
			doc = &Document{SchemaVersion: SchemaVersion, Bindings: []Binding{}}
		} else if readErr != nil {
			return readErr
		}
		existingIDs := make(map[string]bool, len(doc.Bindings))
		existingKeys := make(map[string]bool, len(doc.Bindings))
		for _, binding := range doc.Bindings {
			existingIDs[binding.ID] = true
			existingKeys[stringKey(binding.AnnotationID, binding.CommitSHA, binding.Path, binding.Relation)] = true
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		for _, input := range normalized {
			key := stringKey(input.AnnotationID, input.CommitSHA, input.Path, input.Relation)
			if existingKeys[key] {
				skipped++
				continue
			}
			id, err := newID(existingIDs)
			if err != nil {
				return err
			}
			existingIDs[id] = true
			existingKeys[key] = true
			added = append(added, Binding{
				ID: id, AnnotationID: input.AnnotationID, CommitSHA: input.CommitSHA,
				Path: input.Path, Relation: input.Relation,
				ContentSHA256: input.ContentSHA256, ByteLen: input.ByteLen,
				LineCount: input.LineCount, Binary: input.Binary, CreatedAt: now,
			})
		}
		if len(added) == 0 {
			return nil
		}
		doc.Bindings = append(doc.Bindings, added...)
		if err := validateDocument(doc); err != nil {
			return err
		}
		if err := writeAtomic(path, doc); err != nil {
			return err
		}
		check, err := readDocument(path)
		if err != nil {
			return fmt.Errorf("写入后复核失败：%w", err)
		}
		seen := map[string]bool{}
		for _, binding := range check.Bindings {
			seen[binding.ID] = true
		}
		for _, binding := range added {
			if !seen[binding.ID] {
				return fmt.Errorf("写入后复核失败：缺少绑定 %s", binding.ID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return added, skipped, nil
}

func stringKey(annotationID, commitSHA, path, relation string) string {
	return strings.Join([]string{annotationID, commitSHA, path, relation}, "\x00")
}
