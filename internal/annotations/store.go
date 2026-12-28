package annotations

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
)

func readDocument(path string) (*Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotInitialized
		}
		return nil, err
	}
	var doc Document
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("注释库不是合法 JSON：%w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("注释库 JSON 后有多余内容")
	}
	if err := validateDocument(&doc); err != nil {
		return nil, fmt.Errorf("注释库结构无效：%w", err)
	}
	sortForOutput(doc.Annotations)
	return &doc, nil
}

func marshalDocument(doc *Document) ([]byte, error) {
	sortForOutput(doc.Annotations)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "annotations-*.tmp")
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
	lockPath := filepath.Join(dir, "annotations.lock")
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
			return fmt.Errorf("无法获取注释写入锁：%w", err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 2*time.Minute {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("写入超时：另一个 dieci 进程正在修改注释")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Init 创建空的注释库；重复执行不覆盖已有内容。
func Init(root string) (path string, created bool, err error) {
	abs, err := filepathAbs(root)
	if err != nil {
		return "", false, err
	}
	path = StorePath(abs)
	err = withLock(abs, func() error {
		if _, statErr := os.Stat(path); statErr == nil {
			if _, loadErr := readDocument(path); loadErr != nil {
				return fmt.Errorf("已有注释库无法读取，未覆盖：%w", loadErr)
			}
			created = false
			return nil
		}
		doc := &Document{SchemaVersion: SchemaVersion, Annotations: []Annotation{}}
		data, marshalErr := marshalDocument(doc)
		if marshalErr != nil {
			return marshalErr
		}
		if writeErr := writeAtomic(path, data); writeErr != nil {
			return writeErr
		}
		created = true
		return nil
	})
	return path, created, err
}

// Add 追加一条注释。读改写全程持锁，写临时文件后原子替换。
func Add(root string, input AddInput) (Annotation, error) {
	abs, err := filepathAbs(root)
	if err != nil {
		return Annotation{}, err
	}
	normalized, err := normalizeInput(input)
	if err != nil {
		return Annotation{}, err
	}
	path := StorePath(abs)
	var added Annotation
	err = withLock(abs, func() error {
		doc, loadErr := readDocument(path)
		if errors.Is(loadErr, ErrNotInitialized) {
			doc = &Document{SchemaVersion: SchemaVersion, Annotations: []Annotation{}}
		} else if loadErr != nil {
			return loadErr
		}
		byID := make(map[string]Annotation, len(doc.Annotations))
		for _, annotation := range doc.Annotations {
			byID[annotation.ID] = annotation
		}
		if IsFeature(normalized.Kind) {
			if normalized.ParentID == "" {
				return errors.New("功能说明 kind=feature 必须指定 --parent，作为业务注释的子注释")
			}
			if _, ok := byID[normalized.ParentID]; !ok {
				return fmt.Errorf("父注释不存在：%s", normalized.ParentID)
			}
			cursor := normalized.ParentID
			foundBusiness := false
			for cursor != "" {
				parent, ok := byID[cursor]
				if !ok {
					return fmt.Errorf("父注释不存在：%s", cursor)
				}
				if !IsFeature(parent.Kind) {
					foundBusiness = true
					break
				}
				cursor = parent.ParentID
			}
			if !foundBusiness {
				return errors.New("功能说明的父注释链必须通向业务注释")
			}
		}
		if normalized.ParentID != "" {
			parent, found := byID[normalized.ParentID]
			if !found {
				return fmt.Errorf("父注释不存在：%s", normalized.ParentID)
			}
			if !IsFeature(normalized.Kind) && IsFeature(parent.Kind) {
				return fmt.Errorf("业务注释不能挂在功能说明 %s 下面", normalized.ParentID)
			}
		}
		existing := make(map[string]bool, len(doc.Annotations))
		for _, annotation := range doc.Annotations {
			existing[annotation.ID] = true
		}
		id, idErr := newID(existing)
		if idErr != nil {
			return idErr
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		added = Annotation{
			ID:        id,
			Kind:      normalized.Kind,
			Title:     normalized.Title,
			Statement: normalized.Statement,
			ParentID:  normalized.ParentID,
			Status:    "active",
			CreatedAt: now,
			UpdatedAt: now,
		}
		doc.Annotations = append(doc.Annotations, added)
		doc.SchemaVersion = SchemaVersion
		if validateErr := validateDocument(doc); validateErr != nil {
			return validateErr
		}
		data, marshalErr := marshalDocument(doc)
		if marshalErr != nil {
			return marshalErr
		}
		if writeErr := writeAtomic(path, data); writeErr != nil {
			return writeErr
		}
		// 写回后重新解析，确认新记录确实落盘。
		check, checkErr := readDocument(path)
		if checkErr != nil {
			return fmt.Errorf("写入后复核失败：%w", checkErr)
		}
		for _, annotation := range check.Annotations {
			if annotation.ID == added.ID && annotation.Title == added.Title && annotation.Statement == added.Statement {
				return nil
			}
		}
		return errors.New("写入后复核失败：新注释未出现在文件中")
	})
	if err != nil {
		return Annotation{}, err
	}
	return added, nil
}

func Load(root string) (*Document, error) {
	abs, err := filepathAbs(root)
	if err != nil {
		return nil, err
	}
	return readDocument(StorePath(abs))
}

func List(root string) ([]Annotation, error) {
	doc, err := Load(root)
	if err != nil {
		return nil, err
	}
	return doc.Annotations, nil
}

func newID(existing map[string]bool) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		random := make([]byte, 6)
		if _, err := rand.Read(random); err != nil {
			return "", fmt.Errorf("生成注释 ID 失败：%w", err)
		}
		id := "ann-" + hex.EncodeToString(random)
		if !existing[id] {
			return id, nil
		}
	}
	return "", errors.New("生成唯一注释 ID 失败")
}
