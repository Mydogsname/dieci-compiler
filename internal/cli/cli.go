package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/bindings"
	"github.com/Mydogsname/dieci-compiler/internal/codebind"
	"github.com/Mydogsname/dieci-compiler/internal/webui"
)

const Version = "0.3.0"

const rootUsage = `dieci 收集 AI 写的结构化注释。

用法：
  dieci init
  dieci annotate add --kind <类型> --title <标题> --body <正文> [--parent <注释ID>] [--json]
  dieci annotate add --from-json [--json]   # 从 stdin 读取 {kind,title,statement,parentId}
  dieci annotate list [--json]
  dieci record --annotation <注释ID> --file <已提交文件> [--file ...] [--relation implements] [--json]
  dieci ui [--addr 127.0.0.1:4173]             # 启动只读本地查看界面
  dieci version

注释类型：
  goal 目标 / module 模块 / requirement 需求 / constraint 约束
  scenario 场景 / acceptance 验收 / decision 决策 / note 说明

注释保存在 .dieci/annotations.json，代码关系保存在 .dieci/bindings.json。
record 只读取 Git HEAD 中已提交且工作区无未提交改动的文件；不修改代码。
当前不检查提交；hook / CI 留到后续版本。
`

const annotateUsage = `用法：
  dieci annotate add --kind <类型> --title <标题> --body <正文> [--parent <注释ID>] [--json]
  dieci annotate add --from-json [--json]
  dieci annotate list [--json]
`

const recordUsage = `用法：
  dieci record --annotation <注释ID> --file <仓库相对路径> [--file ...]
               [--relation implements|supports|tests|references] [--json]

只收集 Git HEAD 中已提交的文件；文件在工作区有未提交改动或尚未跟踪会被拒绝。
`

type addResult struct {
	OK         bool                    `json:"ok"`
	Annotation *annotations.Annotation `json:"annotation,omitempty"`
	Path       string                  `json:"path,omitempty"`
	Error      string                  `json:"error,omitempty"`
}

type recordResult struct {
	OK           bool               `json:"ok"`
	AnnotationID string             `json:"annotationId,omitempty"`
	CommitSHA    string             `json:"commitSha,omitempty"`
	Bindings     []bindings.Binding `json:"bindings,omitempty"`
	Skipped      int                `json:"skipped,omitempty"`
	Path         string             `json:"path,omitempty"`
	Error        string             `json:"error,omitempty"`
}

type listResult struct {
	SchemaVersion int                      `json:"schemaVersion"`
	Annotations   []annotations.Annotation `json:"annotations"`
	Bindings      []bindings.Binding       `json:"bindings"`
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("文件路径不能为空")
	}
	*s = append(*s, value)
	return nil
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, rootUsage)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, rootUsage)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "dieci %s\n", Version)
		return 0
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "annotate":
		return runAnnotate(args[1:], stdin, stdout, stderr)
	case "record":
		return runRecord(args[1:], stdout, stderr)
	case "ui":
		return runUI(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "未知命令：%s\n\n%s", args[0], rootUsage)
		return 2
	}
}

func runUI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:4173", "只读界面监听地址，仅允许本机回环地址")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "不接受位置参数：%s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	if err := webui.ValidateListenAddr(*addr); err != nil {
		fmt.Fprintf(stderr, "dieci: %v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "dieci: %v\n", err)
		return 1
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(stderr, "dieci: 无法监听 %s：%v\n", *addr, err)
		return 1
	}
	defer listener.Close()
	fmt.Fprintf(stdout, "只读界面：http://%s\n数据目录：%s/%s\n按 Ctrl+C 退出。\n",
		listener.Addr().String(), cwd, ".dieci")
	server := &http.Server{Handler: webui.Handler(cwd)}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "dieci: 界面服务失败：%v\n", err)
		return 1
	}
	return 0
}

func runInit(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "init 不接受参数")
		return 2
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "dieci: %v\n", err)
		return 1
	}
	path, created, err := annotations.Init(cwd)
	if err != nil {
		fmt.Fprintf(stderr, "dieci: 初始化失败：%v\n", err)
		return 1
	}
	state := "已存在，保持不变"
	if created {
		state = "已创建"
	}
	fmt.Fprintf(stdout, "注释库%s：%s\n", state, path)
	return 0
}

func runAnnotate(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, annotateUsage)
		return 2
	}
	switch args[0] {
	case "add":
		return runAdd(args[1:], stdin, stdout, stderr)
	case "list":
		return runList(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, annotateUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "未知 annotate 子命令：%s\n\n%s", args[0], annotateUsage)
		return 2
	}
}

func runAdd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("annotate add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("kind", "", "注释类型："+strings.Join(annotations.KindNames(), " / "))
	title := fs.String("title", "", "标题")
	body := fs.String("body", "", "正文；写清要做什么、约束或理由")
	parent := fs.String("parent", "", "父注释 ID，可选")
	fromJSON := fs.Bool("from-json", false, `从 stdin 读取 JSON：{"kind","title","statement","parentId"}`)
	jsonOut := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "不接受位置参数：%s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	fail := func(err error) int {
		if *jsonOut {
			writeJSON(stdout, addResult{OK: false, Error: err.Error()})
		}
		fmt.Fprintf(stderr, "dieci: 写注释失败：%v\n", err)
		return 1
	}
	var input annotations.AddInput
	if *fromJSON {
		if *kind != "" || *title != "" || *body != "" || *parent != "" {
			return fail(errors.New("--from-json 不能与 --kind/--title/--body/--parent 同时使用"))
		}
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			return fail(fmt.Errorf("读取 stdin JSON 失败：%w", err))
		}
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			return fail(errors.New("stdin JSON 后有多余内容"))
		}
	} else {
		input = annotations.AddInput{
			Kind:      *kind,
			Title:     *title,
			Statement: *body,
			ParentID:  *parent,
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	added, err := annotations.Add(cwd, input)
	if err != nil {
		return fail(err)
	}
	if *jsonOut {
		writeJSON(stdout, addResult{
			OK:         true,
			Annotation: &added,
			Path:       annotations.StoreDir + "/" + annotations.StoreFileName,
		})
		return 0
	}
	parentLine := "无（顶层）"
	if added.ParentID != "" {
		parentLine = added.ParentID
	}
	fmt.Fprintf(stdout, "注释已写入：%s\n类型：%s（%s）\n标题：%s\n内容：%s\n上级：%s\n状态：%s\n文件：%s\n",
		added.ID,
		added.Kind, annotations.KindLabel(added.Kind),
		added.Title,
		added.Statement,
		parentLine,
		added.Status,
		annotations.StoreDir+"/"+annotations.StoreFileName,
	)
	return 0
}

func runList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("annotate list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "输出完整 JSON 注释库")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "不接受位置参数：%s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "dieci: %v\n", err)
		return 1
	}
	doc, err := annotations.Load(cwd)
	if err != nil {
		if errors.Is(err, annotations.ErrNotInitialized) {
			fmt.Fprintf(stderr, "dieci: %v\n", err)
			return 1
		}
		fmt.Fprintf(stderr, "dieci: 读取注释失败：%v\n", err)
		return 1
	}
	bindDoc, err := bindings.Load(cwd)
	if err != nil {
		fmt.Fprintf(stderr, "dieci: 读取代码绑定失败：%v\n", err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, listResult{
			SchemaVersion: doc.SchemaVersion,
			Annotations:   doc.Annotations,
			Bindings:      bindDoc.Bindings,
		})
		return 0
	}
	links := make([]annotations.CodeLink, 0, len(bindDoc.Bindings))
	for _, binding := range bindDoc.Bindings {
		links = append(links, annotations.CodeLink{
			AnnotationID: binding.AnnotationID,
			Path:         binding.Path,
			CommitSHA:    binding.CommitSHA,
			Relation:     binding.Relation,
			LineCount:    binding.LineCount,
			Binary:       binding.Binary,
			CreatedAt:    binding.CreatedAt,
		})
	}
	fmt.Fprintf(stdout, "注释树（%d 条，代码关系 %d 条）\n\n%s\n",
		len(doc.Annotations), len(bindDoc.Bindings),
		annotations.RenderTreeWithLinks(doc.Annotations, links))
	return 0
}

func runRecord(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	annotationID := fs.String("annotation", "", "注释 ID")
	relation := fs.String("relation", "implements", "关系："+strings.Join(bindings.RelationNames(), " / "))
	var files stringList
	fs.Var(&files, "file", "Git HEAD 中的仓库相对文件路径，可重复")
	jsonOut := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "不接受位置参数：%s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	fail := func(err error) int {
		if *jsonOut {
			writeJSON(stdout, recordResult{OK: false, Error: err.Error()})
		}
		fmt.Fprintf(stderr, "dieci: 收集代码失败：%v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	result, err := codebind.Record(cwd, *annotationID, files, *relation)
	if err != nil {
		return fail(err)
	}
	if *jsonOut {
		writeJSON(stdout, recordResult{
			OK:           true,
			AnnotationID: result.AnnotationID,
			CommitSHA:    result.CommitSHA,
			Bindings:     result.Added,
			Skipped:      result.Skipped,
			Path:         bindings.StoreDir + "/" + bindings.FileName,
		})
		return 0
	}
	fmt.Fprintf(stdout, "代码已收集并建立注释关系。\n注释：%s\n提交：%s\n新增绑定：%d\n跳过已存在：%d\n",
		result.AnnotationID, result.CommitSHA, len(result.Added), result.Skipped)
	for _, binding := range result.Added {
		detail := ""
		if binding.LineCount != nil {
			detail = fmt.Sprintf("，%d 行", *binding.LineCount)
		} else if binding.Binary {
			detail += "，二进制"
		}
		fmt.Fprintf(stdout, "- %s（%s%s）→ %s [%s]\n",
			binding.Path, binding.Relation, detail, binding.AnnotationID, binding.ID)
	}
	fmt.Fprintf(stdout, "文件：%s\n", bindings.StoreDir+"/"+bindings.FileName)
	return 0
}

func writeJSON(w io.Writer, value any) {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}
