package upreviews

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
	"unicode/utf8"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/comments"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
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
		return nil, fmt.Errorf("向上评审库不是合法 JSON：%w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("向上评审库 JSON 后有多余内容")
	}
	if err := validateDocument(&doc); err != nil {
		return nil, fmt.Errorf("向上评审库结构无效：%w", err)
	}
	sortForOutput(doc.Reviews)
	return &doc, nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "up-reviews-*.tmp")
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
	lockPath := filepath.Join(dir, "up-reviews.lock")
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
			return fmt.Errorf("无法获取向上评审写入锁：%w", err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 2*time.Minute {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("写入超时：另一个 dieci 进程正在修改向上评审")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func newID(existing map[string]bool) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		random := make([]byte, 6)
		if _, err := rand.Read(random); err != nil {
			return "", fmt.Errorf("生成向上评审 ID 失败：%w", err)
		}
		id := "urev-" + hex.EncodeToString(random)
		if !existing[id] {
			return id, nil
		}
	}
	return "", errors.New("生成唯一向上评审 ID 失败")
}

func marshalDocument(doc *Document) ([]byte, error) {
	sortForOutput(doc.Reviews)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Init 创建空的向上评审库；重复执行不覆盖已有内容。
func Init(root string) (path string, created bool, err error) {
	abs, err := filepathAbs(root)
	if err != nil {
		return "", false, err
	}
	path = StorePath(abs)
	err = withLock(abs, func() error {
		if _, statErr := os.Stat(path); statErr == nil {
			if _, loadErr := readDocument(path); loadErr != nil {
				return fmt.Errorf("已有向上评审库无法读取，未覆盖：%w", loadErr)
			}
			created = false
			return nil
		}
		doc := &Document{SchemaVersion: SchemaVersion, Reviews: []Review{}}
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

// Load 读取并校验向上评审库；文件不存在时返回空库。
func Load(root string) (*Document, error) {
	doc, err := readDocument(StorePath(root))
	if errors.Is(err, os.ErrNotExist) {
		return &Document{SchemaVersion: SchemaVersion, Reviews: []Review{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// List 返回全部向上评审记录。
func List(root string) ([]Review, error) {
	doc, err := Load(root)
	if err != nil {
		return nil, err
	}
	return doc.Reviews, nil
}

// Create 校验代码逻辑、注释引用和结论，然后追加一条不可变的向上评审记录。
// 评审人固定为服务端给定的 AI 名称。
func Create(root string, input Input, reviewerName string) (Review, error) {
	abs, err := filepathAbs(root)
	if err != nil {
		return Review{}, err
	}
	logicID := strings.TrimSpace(input.LogicID)
	commentID := strings.TrimSpace(input.CommentID)
	result := strings.TrimSpace(input.Result)
	reviewerName = strings.TrimSpace(reviewerName)
	if logicID == "" {
		return Review{}, errors.New("logicId 不能为空")
	}
	if commentID == "" {
		return Review{}, errors.New("commentId 不能为空")
	}
	if !IsResult(result) {
		return Review{}, fmt.Errorf("result 只能是 consistent / partial / contradictory / insufficient：%s", input.Result)
	}
	if reviewerName == "" {
		return Review{}, errors.New("reviewer.name 不能为空")
	}
	if utf8.RuneCountInString(reviewerName) > 200 {
		return Review{}, errors.New("reviewer.name 太长（最多 200 字符）")
	}

	logicDoc, err := annotations.Load(abs)
	if err != nil {
		if errors.Is(err, annotations.ErrNotInitialized) {
			return Review{}, errors.New("代码逻辑库尚未初始化，请先运行 dieci init")
		}
		return Review{}, err
	}
	logic, ok := annotations.Find(logicDoc.Annotations, logicID)
	if !ok {
		return Review{}, fmt.Errorf("代码逻辑不存在：%s", logicID)
	}
	if !annotations.IsLogic(logic.Kind) {
		return Review{}, fmt.Errorf("只能评审 kind=logic 的代码逻辑：%s 是 %s", logic.ID, logic.Kind)
	}
	if logic.Status != "active" {
		return Review{}, fmt.Errorf("代码逻辑不是 active 状态：%s（%s）", logic.ID, logic.Status)
	}
	commentDoc, err := comments.Load(abs)
	if err != nil {
		return Review{}, err
	}
	var comment comments.Annotation
	found := false
	for _, item := range commentDoc.Comments {
		if item.ID == commentID {
			comment = item
			found = true
			break
		}
	}
	if !found {
		return Review{}, fmt.Errorf("注释不存在：%s", commentID)
	}
	if comment.LogicID != logicID {
		return Review{}, fmt.Errorf("注释 %s 不属于代码逻辑 %s", commentID, logicID)
	}
	logicHash := reviews.LogicHash(logic)
	commentHash := comments.ContentHash(comment)

	path := StorePath(abs)
	var created Review
	err = withLock(abs, func() error {
		doc, readErr := readDocument(path)
		if errors.Is(readErr, os.ErrNotExist) {
			doc = &Document{SchemaVersion: SchemaVersion, Reviews: []Review{}}
		} else if readErr != nil {
			return readErr
		}
		existing := make(map[string]bool, len(doc.Reviews))
		for _, item := range doc.Reviews {
			existing[item.ID] = true
		}
		id, idErr := newID(existing)
		if idErr != nil {
			return idErr
		}
		created = Review{
			ID:          id,
			Direction:   DirectionUp,
			LogicID:     logic.ID,
			LogicHash:   logicHash,
			CommentID:   comment.ID,
			CommentHash: commentHash,
			Result:      result,
			Reviewer:    reviews.Reviewer{Type: reviews.ReviewerAI, Name: reviewerName},
			CreatedAt:   time.Now().UTC().Format(time.RFC3339Nano),
		}
		doc.Reviews = append(doc.Reviews, created)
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
		check, checkErr := readDocument(path)
		if checkErr != nil {
			return fmt.Errorf("写入后复核失败：%w", checkErr)
		}
		for _, item := range check.Reviews {
			if item.ID == created.ID && item.LogicHash == created.LogicHash &&
				item.CommentID == created.CommentID && item.CommentHash == created.CommentHash &&
				item.Result == created.Result {
				return nil
			}
		}
		return errors.New("写入后复核失败：新向上评审未出现在文件中")
	})
	if err != nil {
		return Review{}, err
	}
	return created, nil
}

func sortForOutput(list []Review) {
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
