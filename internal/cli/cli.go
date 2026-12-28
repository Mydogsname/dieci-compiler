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
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
	"github.com/Mydogsname/dieci-compiler/internal/webui"
)

const Version = "0.5.0"

const rootUsage = `dieci 记录代码逻辑描述和真实代码片段。

用法：
  dieci init
  dieci annotate add [--kind logic] --title <标题> --body <正文> [--json]
  dieci annotate add --from-json [--json]   # 从 stdin 读取 {kind,title,statement}
  dieci annotate list [--json]
  dieci record --logic <代码逻辑ID> --file <文件> --start <起始行> --end <结束行> [--relation implements] [--json]
  dieci ui [--addr 127.0.0.1:4173]             # 启动只读本地查看界面
  dieci version

当前版本只处理两层：
- 代码逻辑描述（kind=logic）：说清一段代码在什么条件下做什么、输入输出、副作用和边界。
- 代码片段：保存工作区文件的实际行范围、代码原文、内容指纹和采集时间。

代码逻辑描述保存在 .dieci/annotations.json，代码片段保存在 .dieci/snippets.json。
record 读取工作区当前文件；不读取 Git commit，不修改代码。
语义核对暂不实现，工具只保证对象存在、关系完整。
`

const annotateUsage = `用法：
  dieci annotate add [--kind logic] --title <标题> --body <正文> [--json]
  dieci annotate add --from-json [--json]
  dieci annotate list [--json]
`

const recordUsage = `用法：
  dieci record --logic <代码逻辑ID> --file <工作区相对路径> --start <起始行> --end <结束行>
               [--relation implements|supports|tests|references] [--json]

读取文件的实际行范围（从 1 开始，含首尾），保存代码原文、哈希与采集时间。
--logic 可以重复；每个代码片段至少关联一条 kind=logic 的代码逻辑描述。
不读取 Git commit，不要求文件已提交，不修改代码。
`

type addResult struct {
	OK    bool                    `json:"ok"`
	Logic *annotations.Annotation `json:"logic,omitempty"`
	Path  string                  `json:"path,omitempty"`
	Error string                  `json:"error,omitempty"`
}

type recordResult struct {
	OK          bool                 `json:"ok"`
	Snippet     *snippets.Snippet    `json:"snippet,omitempty"`
	Created     bool                 `json:"created,omitempty"`
	AddedLogics []snippets.LogicLink `json:"addedLogics,omitempty"`
	Skipped     int                  `json:"skipped,omitempty"`
	Path        string               `json:"path,omitempty"`
	Error       string               `json:"error,omitempty"`
}

type listResult struct {
	SchemaVersion int                      `json:"schemaVersion"`
	Annotations   []annotations.Annotation `json:"annotations"`
	Snippets      []snippets.Snippet       `json:"snippets"`
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("参数值不能为空")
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
	fmt.Fprintf(stdout, "代码逻辑库%s：%s\n", state, path)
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
	kind := fs.String("kind", "", "代码逻辑类型（可省略，默认 logic）："+strings.Join(annotations.KindNames(), " / "))
	title := fs.String("title", "", "标题")
	body := fs.String("body", "", "代码逻辑描述：说清条件、输入输出、状态变化、副作用和边界")
	fromJSON := fs.Bool("from-json", false, `从 stdin 读取 JSON：{"kind","title","statement"}`)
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
		fmt.Fprintf(stderr, "dieci: 写代码逻辑失败：%v\n", err)
		return 1
	}
	var input annotations.AddInput
	if *fromJSON {
		if *kind != "" || *title != "" || *body != "" {
			return fail(errors.New("--from-json 不能与 --kind/--title/--body 同时使用"))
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
			OK:    true,
			Logic: &added,
			Path:  annotations.StoreDir + "/" + annotations.StoreFileName,
		})
		return 0
	}
	fmt.Fprintf(stdout, "代码逻辑已写入：%s\n类型：%s（%s）\n标题：%s\n内容：%s\n状态：%s\n文件：%s\n",
		added.ID,
		added.Kind, annotations.KindLabel(added.Kind),
		added.Title,
		added.Statement,
		added.Status,
		annotations.StoreDir+"/"+annotations.StoreFileName,
	)
	return 0
}

func runList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("annotate list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "输出完整 JSON 代码逻辑库")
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
		fmt.Fprintf(stderr, "dieci: 读取代码逻辑失败：%v\n", err)
		return 1
	}
	snippetDoc, err := snippets.Load(cwd)
	if err != nil {
		fmt.Fprintf(stderr, "dieci: 读取代码片段失败：%v\n", err)
		return 1
	}
	if *jsonOut {
		writeJSON(stdout, listResult{
			SchemaVersion: doc.SchemaVersion,
			Annotations:   doc.Annotations,
			Snippets:      snippetDoc.Snippets,
		})
		return 0
	}
	links := make([]annotations.CodeLink, 0, len(snippetDoc.Snippets))
	for _, snippet := range snippetDoc.Snippets {
		for _, logic := range snippet.Logics {
			links = append(links, annotations.CodeLink{
				LogicID:    logic.LogicID,
				Path:       snippet.FilePath,
				Language:   snippet.Language,
				StartLine:  snippet.StartLine,
				EndLine:    snippet.EndLine,
				Relation:   logic.Relation,
				SnippetID:  snippet.ID,
				CapturedAt: snippet.CapturedAt,
			})
		}
	}
	fmt.Fprintf(stdout, "代码逻辑（%d 条，代码片段 %d 个）\n\n%s\n",
		len(doc.Annotations), len(snippetDoc.Snippets),
		annotations.RenderListWithLinks(doc.Annotations, links))
	return 0
}

func runRecord(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var logicIDs stringList
	fs.Var(&logicIDs, "logic", "代码逻辑 ID（kind=logic），可重复")
	file := fs.String("file", "", "工作区相对文件路径")
	startLine := fs.Int("start", 0, "起始行（从 1 开始，包含）")
	endLine := fs.Int("end", 0, "结束行（包含）")
	relation := fs.String("relation", "implements", "关系："+strings.Join(snippets.RelationNames(), " / "))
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
		fmt.Fprintf(stderr, "dieci: 收集代码片段失败：%v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	result, err := snippets.Record(cwd, snippets.Input{
		LogicIDs:  logicIDs,
		FilePath:  *file,
		StartLine: *startLine,
		EndLine:   *endLine,
		Relation:  *relation,
	})
	if err != nil {
		return fail(err)
	}
	if *jsonOut {
		writeJSON(stdout, recordResult{
			OK:          true,
			Snippet:     &result.Snippet,
			Created:     result.Created,
			AddedLogics: result.AddedLogics,
			Skipped:     result.Skipped,
			Path:        snippets.StoreDir + "/" + snippets.FileName,
		})
		return 0
	}
	state := "复用已有代码片段"
	if result.Created {
		state = "新增代码片段"
	}
	fmt.Fprintf(stdout, "%s：%s\n位置：%s:%d-%d（%s）\n采集时间：%s\n新增代码逻辑关系：%d，跳过已存在：%d\n",
		state, result.Snippet.ID, result.Snippet.FilePath,
		result.Snippet.StartLine, result.Snippet.EndLine, result.Snippet.Language,
		result.Snippet.CapturedAt, len(result.AddedLogics), result.Skipped)
	for _, logic := range result.AddedLogics {
		fmt.Fprintf(stdout, "- %s（%s）\n", logic.LogicID, logic.Relation)
	}
	fmt.Fprintf(stdout, "文件：%s\n", snippets.StoreDir+"/"+snippets.FileName)
	return 0
}

func writeJSON(w io.Writer, value any) {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}
