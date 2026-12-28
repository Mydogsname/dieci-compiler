package codebind

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/bindings"
	"github.com/Mydogsname/dieci-compiler/internal/gitx"
)

type Result struct {
	AnnotationID string
	CommitSHA    string
	Added        []bindings.Binding
	Skipped      int
}

// Record 把已有注释绑定到 Git HEAD 中已提交的文件；不读取工作区、不修改代码。
func Record(root, annotationID string, files []string, relation string) (Result, error) {
	annotationID = strings.TrimSpace(annotationID)
	if annotationID == "" {
		return Result{}, errors.New("`--annotation` 不能为空")
	}
	relation = strings.TrimSpace(relation)
	if !bindings.IsRelation(relation) {
		return Result{}, fmt.Errorf("`--relation` 只能是：%s", strings.Join(bindings.RelationNames(), " / "))
	}
	if len(files) == 0 {
		return Result{}, errors.New("至少需要一个 `--file`")
	}
	annotationDoc, err := annotations.Load(root)
	if err != nil {
		if errors.Is(err, annotations.ErrNotInitialized) {
			return Result{}, errors.New("注释库尚未初始化，请先 dieci init 并用 annotate add 写注释")
		}
		return Result{}, err
	}
	annotation, ok := annotations.Find(annotationDoc.Annotations, annotationID)
	if !ok {
		return Result{}, fmt.Errorf("注释不存在：%s", annotationID)
	}
	if annotation.Status != "active" {
		return Result{}, fmt.Errorf("注释不是 active 状态：%s（%s）", annotationID, annotation.Status)
	}
	head, err := gitx.Head(root)
	if err != nil {
		return Result{}, err
	}
	seen := map[string]bool{}
	inputs := make([]bindings.Input, 0, len(files))
	for _, raw := range files {
		path, err := gitx.NormalizePath(raw)
		if err != nil {
			return Result{}, err
		}
		if seen[path] {
			return Result{}, fmt.Errorf("重复的文件参数：%s", path)
		}
		seen[path] = true
		fact, err := gitx.CheckCommittedFile(root, head, path)
		if err != nil {
			return Result{}, err
		}
		inputs = append(inputs, bindings.Input{
			AnnotationID: annotationID, CommitSHA: head, Path: fact.Path,
			Relation: relation, ContentSHA256: fact.ContentSHA256,
			ByteLen: fact.ByteLen, LineCount: fact.LineCount, Binary: fact.Binary,
		})
	}
	added, skipped, err := bindings.AddMany(root, inputs)
	if err != nil {
		return Result{}, err
	}
	return Result{AnnotationID: annotationID, CommitSHA: head, Added: added, Skipped: skipped}, nil
}
