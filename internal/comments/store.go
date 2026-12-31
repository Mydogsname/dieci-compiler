package comments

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
	"sort"
	"strings"
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
)

func readDocument(path string, logics map[string]annotations.Annotation) (*Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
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
	if err := validateDocument(&doc, logics); err != nil {
		return nil, fmt.Errorf("注释库结构无效：%w", err)
	}
	sortForOutput(doc.Comments)
	return &doc, nil
}

func loadLogics(root string) (map[string]annotations.Annotation, error) {
	doc, err := annotations.Load(root)
	if err != nil {
		if errors.Is(err, annotations.ErrNotInitialized) {
			return nil, errors.New("代码逻辑库尚未初始化，请先运行 dieci init")
		}
		return nil, err
	}
	logics := make(map[string]annotations.Annotation, len(doc.Annotations))
	for _, annotation := range doc.Annotations {
		logics[annotation.ID] = annotation
	}
	return logics, nil
}

func marshalDocument(doc *Document) ([]byte, error) {
	sortForOutput(doc.Comments)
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
	temp, err := os.CreateTemp(dir, "comments-*.tmp")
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
	lockPath := filepath.Join(dir, "comments.lock")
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
			return errors.New("写入超时：另一个 dieci 进程正在修改注释库")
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
		if _, logicErr := loadLogics(abs); logicErr != nil {
			return logicErr
		}
		if _, statErr := os.Stat(path); statErr == nil {
			logics, logicErr := loadLogics(abs)
			if logicErr != nil {
				return fmt.Errorf("已有注释库无法读取，未覆盖：%w", logicErr)
			}
			if _, loadErr := readDocument(path, logics); loadErr != nil {
				return fmt.Errorf("已有注释库无法读取，未覆盖：%w", loadErr)
			}
			created = false
			return nil
		}
		doc := &Document{SchemaVersion: SchemaVersion, Comments: []Annotation{}}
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

// Create 创建一条注释。logicId 必须指向存在、kind=logic 且 active 的代码逻辑。
func Create(root string, input CreateInput) (Annotation, error) {
	abs, err := filepathAbs(root)
	if err != nil {
		return Annotation{}, err
	}
	logicID := strings.TrimSpace(input.LogicID)
	if logicID == "" {
		return Annotation{}, errors.New("logicId 不能为空")
	}
	if err := validateText(input.Text); err != nil {
		return Annotation{}, err
	}
	path := StorePath(abs)
	var created Annotation
	err = withLock(abs, func() error {
		logics, logicErr := loadLogics(abs)
		if logicErr != nil {
			return logicErr
		}
		logic, ok := logics[logicID]
		if !ok {
			return fmt.Errorf("代码逻辑不存在：%s", logicID)
		}
		if !annotations.IsLogic(logic.Kind) {
			return fmt.Errorf("只能为 kind=logic 的代码逻辑写注释：%s 是 %s", logic.ID, logic.Kind)
		}
		if logic.Status != "active" {
			return fmt.Errorf("代码逻辑不是 active 状态：%s（%s）", logic.ID, logic.Status)
		}
		doc, readErr := readDocument(path, logics)
		if errors.Is(readErr, os.ErrNotExist) {
			doc = &Document{SchemaVersion: SchemaVersion, Comments: []Annotation{}}
		} else if readErr != nil {
			return readErr
		}
		existing := make(map[string]bool, len(doc.Comments))
		for _, comment := range doc.Comments {
			existing[comment.ID] = true
		}
		id, idErr := newID(existing)
		if idErr != nil {
			return idErr
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		created = Annotation{
			ID:        id,
			LogicID:   logic.ID,
			Text:      input.Text,
			CreatedAt: now,
			UpdatedAt: now,
		}
		doc.Comments = append(doc.Comments, created)
		if validateErr := validateDocument(doc, logics); validateErr != nil {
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
		check, checkErr := readDocument(path, logics)
		if checkErr != nil {
			return fmt.Errorf("写入后复核失败：%w", checkErr)
		}
		for _, comment := range check.Comments {
			if comment.ID == created.ID && comment.LogicID == created.LogicID &&
				comment.Text == created.Text && comment.UpdatedAt == created.UpdatedAt {
				return nil
			}
		}
		return errors.New("写入后复核失败：新注释未出现在文件中")
	})
	if err != nil {
		return Annotation{}, err
	}
	return created, nil
}

// Load 读取并校验注释库；文件不存在时返回空库。
func Load(root string) (*Document, error) {
	abs, err := filepathAbs(root)
	if err != nil {
		return nil, err
	}
	path := StorePath(abs)
	if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
		return &Document{SchemaVersion: SchemaVersion, Comments: []Annotation{}}, nil
	}
	logics, logicErr := loadLogics(abs)
	if logicErr != nil {
		return nil, logicErr
	}
	doc, readErr := readDocument(path, logics)
	if errors.Is(readErr, os.ErrNotExist) {
		return &Document{SchemaVersion: SchemaVersion, Comments: []Annotation{}}, nil
	}
	if readErr != nil {
		return nil, readErr
	}
	return doc, nil
}

// List 返回全部注释。
func List(root string) ([]Annotation, error) {
	doc, err := Load(root)
	if err != nil {
		return nil, err
	}
	return doc.Comments, nil
}

func sortForOutput(list []Annotation) {
	sort.SliceStable(list, func(i, j int) bool {
		ti, erri := time.Parse(time.RFC3339Nano, list[i].CreatedAt)
		tj, errj := time.Parse(time.RFC3339Nano, list[j].CreatedAt)
		if erri == nil && errj == nil && !ti.Equal(tj) {
			return ti.Before(tj)
		}
		if erri != nil || errj != nil {
			if list[i].CreatedAt != list[j].CreatedAt {
				return list[i].CreatedAt < list[j].CreatedAt
			}
		}
		return list[i].ID < list[j].ID
	})
}

func newID(existing map[string]bool) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		random := make([]byte, 6)
		if _, err := rand.Read(random); err != nil {
			return "", fmt.Errorf("生成注释 ID 失败：%w", err)
		}
		id := "cmt-" + hex.EncodeToString(random)
		if !existing[id] {
			return id, nil
		}
	}
	return "", errors.New("生成唯一注释 ID 失败")
}

func filepathAbs(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", fmt.Errorf("工作目录不存在：%w", err)
	}
	return abs, nil
}
