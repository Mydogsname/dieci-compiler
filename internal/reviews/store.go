package reviews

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
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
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
		return nil, fmt.Errorf("语义评审库不是合法 JSON：%w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("语义评审库 JSON 后有多余内容")
	}
	if err := validateDocument(&doc); err != nil {
		return nil, fmt.Errorf("语义评审库结构无效：%w", err)
	}
	sortForOutput(doc.Reviews)
	return &doc, nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "reviews-*.tmp")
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
	lockPath := filepath.Join(dir, "reviews.lock")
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
			return fmt.Errorf("无法获取语义评审写入锁：%w", err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 2*time.Minute {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("写入超时：另一个 dieci 进程正在修改语义评审")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func newID(existing map[string]bool) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		random := make([]byte, 6)
		if _, err := rand.Read(random); err != nil {
			return "", fmt.Errorf("生成评审 ID 失败：%w", err)
		}
		id := "rev-" + hex.EncodeToString(random)
		if !existing[id] {
			return id, nil
		}
	}
	return "", errors.New("生成唯一评审 ID 失败")
}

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

// Add 校验当前内容、目标和证据，然后追加一条不可变的语义评审记录。
func Add(root string, input Input) (Review, error) {
	review, err := prepareReview(root, input)
	if err != nil {
		return Review{}, err
	}
	path := StorePath(root)
	var result Review
	err = withLock(root, func() error {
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
		review.ID = id
		doc.Reviews = append(doc.Reviews, review)
		if validateErr := validateDocument(doc); validateErr != nil {
			return validateErr
		}
		data, marshalErr := json.MarshalIndent(doc, "", "  ")
		if marshalErr != nil {
			return marshalErr
		}
		if writeErr := writeAtomic(path, append(data, '\n')); writeErr != nil {
			return writeErr
		}
		check, checkErr := readDocument(path)
		if checkErr != nil {
			return fmt.Errorf("写入后复核失败：%w", checkErr)
		}
		for _, item := range check.Reviews {
			if item.ID == review.ID && item.Verdict == review.Verdict && item.LogicHash == review.LogicHash {
				result = item
				return nil
			}
		}
		return errors.New("写入后复核失败：新评审未出现在文件中")
	})
	if err != nil {
		return Review{}, err
	}
	return result, nil
}

func prepareReview(root string, input Input) (Review, error) {
	direction := strings.TrimSpace(input.Direction)
	if direction == "" {
		direction = DirectionDown
	}
	if direction != DirectionDown {
		return Review{}, fmt.Errorf("direction 当前只支持 %s：%s", DirectionDown, input.Direction)
	}
	logicID := strings.TrimSpace(input.LogicID)
	if logicID == "" {
		return Review{}, errors.New("logicId 不能为空")
	}
	annotationDoc, err := annotations.Load(root)
	if err != nil {
		if errors.Is(err, annotations.ErrNotInitialized) {
			return Review{}, errors.New("代码逻辑库尚未初始化，请先 dieci init")
		}
		return Review{}, err
	}
	logic, ok := annotations.Find(annotationDoc.Annotations, logicID)
	if !ok {
		return Review{}, fmt.Errorf("代码逻辑不存在：%s", logicID)
	}
	if !annotations.IsLogic(logic.Kind) {
		return Review{}, fmt.Errorf("只能评审 kind=logic 的代码逻辑：%s 是 %s", logic.ID, logic.Kind)
	}
	if logic.Status != "active" {
		return Review{}, fmt.Errorf("代码逻辑不是 active 状态：%s（%s）", logic.ID, logic.Status)
	}
	logicHash := LogicHash(logic)
	if input.LogicHash != logicHash {
		return Review{}, errors.New("logicHash 与当前代码逻辑不一致：代码逻辑描述可能已变化，请重新生成评审输入")
	}
	snippetDoc, err := snippets.Load(root)
	if err != nil {
		return Review{}, err
	}
	snippetByID := make(map[string]snippets.Snippet, len(snippetDoc.Snippets))
	for _, snippet := range snippetDoc.Snippets {
		snippetByID[snippet.ID] = snippet
	}
	linkedTargets := make(map[string]snippets.Snippet)
	for _, snippet := range snippetDoc.Snippets {
		for _, link := range snippet.Logics {
			if link.LogicID == logicID {
				linkedTargets[snippet.ID] = snippet
				break
			}
		}
	}
	currentTargets := make(map[string]snippets.Snippet)
	for _, check := range snippets.CheckSnippets(root, snippetsFromMap(linkedTargets)) {
		if check.Status == snippets.CheckFresh {
			currentTargets[check.SnippetID] = linkedTargets[check.SnippetID]
		}
	}
	if len(currentTargets) == 0 {
		return Review{}, errors.New("该代码逻辑没有当前可用的代码片段（未关联或全部已过期），请先重新采集")
	}
	if len(input.Targets) == 0 {
		return Review{}, errors.New("targets 不能为空，必须覆盖当前关联的全部代码片段")
	}
	submitted := make(map[string]bool, len(input.Targets))
	targets := make([]Target, 0, len(input.Targets))
	for _, target := range input.Targets {
		id := strings.TrimSpace(target.SnippetID)
		if id == "" {
			return Review{}, errors.New("targets.snippetId 不能为空")
		}
		if submitted[id] {
			return Review{}, fmt.Errorf("targets 重复：%s", id)
		}
		submitted[id] = true
		snippet, linked := currentTargets[id]
		if !linked {
			if _, exists := snippetByID[id]; !exists {
				return Review{}, fmt.Errorf("targets 引用了代码片段不存在：%s", id)
			}
			return Review{}, fmt.Errorf("targets 中的代码片段未关联该代码逻辑：%s", id)
		}
		if target.CodeHash != snippet.CodeHash {
			return Review{}, fmt.Errorf("targets 中代码片段 %s 的 codeHash 与当前内容不一致", id)
		}
		targets = append(targets, Target{SnippetID: id, CodeHash: target.CodeHash})
	}
	for id := range currentTargets {
		if !submitted[id] {
			return Review{}, fmt.Errorf("targets 缺少当前关联的代码片段：%s", id)
		}
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].SnippetID < targets[j].SnippetID })
	if len(input.Claims) == 0 {
		return Review{}, errors.New("claims 至少需要一条")
	}
	targetIDs := make(map[string]bool, len(targets))
	for _, target := range targets {
		targetIDs[target.SnippetID] = true
	}
	claims := make([]Claim, 0, len(input.Claims))
	for i, inputClaim := range input.Claims {
		status := strings.ToLower(strings.TrimSpace(inputClaim.Status))
		if !claimStatuses[status] {
			return Review{}, fmt.Errorf("claims[%d].status 不合法：%s", i, inputClaim.Status)
		}
		if status != ClaimInsufficient && len(inputClaim.Evidence) == 0 {
			return Review{}, fmt.Errorf("claims[%d] 为 %s 时必须提供证据", i, status)
		}
		evidence, err := fillEvidence(inputClaim.Evidence, targetIDs, currentTargets)
		if err != nil {
			return Review{}, fmt.Errorf("claims[%d]：%w", i, err)
		}
		claims = append(claims, Claim{
			Text: strings.TrimSpace(inputClaim.Text), Status: status, Evidence: evidence,
		})
	}
	missing := make([]MissingBehavior, 0, len(input.MissingBehaviors))
	for i, inputMissing := range input.MissingBehaviors {
		if len(inputMissing.Evidence) == 0 {
			return Review{}, fmt.Errorf("missingBehaviors[%d] 必须提供证据", i)
		}
		evidence, err := fillEvidence(inputMissing.Evidence, targetIDs, currentTargets)
		if err != nil {
			return Review{}, fmt.Errorf("missingBehaviors[%d]：%w", i, err)
		}
		missing = append(missing, MissingBehavior{
			Text: strings.TrimSpace(inputMissing.Text), Evidence: evidence,
		})
	}
	verdict := ComputeVerdict(claims, missing)
	inputVerdict := strings.TrimSpace(input.Verdict)
	if inputVerdict != "" && inputVerdict != verdict {
		return Review{}, fmt.Errorf("verdict=%s 与逐条结论不一致，应为 %s", inputVerdict, verdict)
	}
	review := Review{
		Direction: DirectionDown,
		LogicID:   logic.ID,
		LogicHash: logicHash,
		Targets:   targets,
		Reviewer: Reviewer{
			Type: strings.ToLower(strings.TrimSpace(input.Reviewer.Type)),
			Name: strings.TrimSpace(input.Reviewer.Name),
		},
		Claims:           claims,
		MissingBehaviors: missing,
		Verdict:          verdict,
		Summary:          strings.TrimSpace(input.Summary),
		CreatedAt:        time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := validateReview(review); err != nil {
		return Review{}, err
	}
	return review, nil
}

func fillEvidence(input []EvidenceInput, targetIDs map[string]bool, snippetsByID map[string]snippets.Snippet) ([]Evidence, error) {
	evidence := make([]Evidence, 0, len(input))
	for i, item := range input {
		snippetID := strings.TrimSpace(item.SnippetID)
		if !targetIDs[snippetID] {
			return nil, fmt.Errorf("evidence[%d].snippetId 不在 targets 中：%s", i, item.SnippetID)
		}
		snippet := snippetsByID[snippetID]
		lines := strings.Split(snippet.CodeText, "\n")
		if item.StartLine < snippet.StartLine || item.EndLine > snippet.EndLine ||
			item.StartLine > item.EndLine {
			return nil, fmt.Errorf("evidence[%d] 行范围 %d-%d 不在代码片段 %d-%d 内",
				i, item.StartLine, item.EndLine, snippet.StartLine, snippet.EndLine)
		}
		start := item.StartLine - snippet.StartLine
		end := item.EndLine - snippet.StartLine + 1
		if start < 0 || end > len(lines) {
			return nil, fmt.Errorf("evidence[%d] 行范围无法从代码原文截取", i)
		}
		quote := strings.Join(lines[start:end], "\n")
		if strings.TrimSpace(quote) == "" {
			return nil, fmt.Errorf("evidence[%d] 引用的是空白行", i)
		}
		evidence = append(evidence, Evidence{
			SnippetID: snippetID,
			StartLine: item.StartLine,
			EndLine:   item.EndLine,
			Quote:     quote,
		})
	}
	return evidence, nil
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

func snippetsFromMap(items map[string]snippets.Snippet) []snippets.Snippet {
	result := make([]snippets.Snippet, 0, len(items))
	for _, snippet := range items {
		result = append(result, snippet)
	}
	return result
}
