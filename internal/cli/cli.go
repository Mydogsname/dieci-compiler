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
	"time"

	"github.com/Mydogsname/dieci-compiler/internal/annotations"
	"github.com/Mydogsname/dieci-compiler/internal/reviewapi"
	"github.com/Mydogsname/dieci-compiler/internal/reviews"
	"github.com/Mydogsname/dieci-compiler/internal/snippets"
	"github.com/Mydogsname/dieci-compiler/internal/verify"
	"github.com/Mydogsname/dieci-compiler/internal/webui"
)

const Version = "0.6.0"

const rootUsage = `dieci 记录代码逻辑描述和真实代码片段。

用法：
  dieci init
  dieci annotate add [--kind logic] --title <标题> --body <正文> [--json]
  dieci annotate add --from-json [--json]   # 从 stdin 读取 {kind,title,statement}
  dieci annotate update --id <代码逻辑ID> --title <标题> --body <正文> [--json]
  dieci annotate update --from-json [--json]   # 从 stdin 读取 {id,title,statement}
  dieci annotate list [--json]
  dieci record --logic <代码逻辑ID> --file <文件> --start <起始行> --end <结束行> [--relation implements] [--json]
  dieci check [--json]                         # 检查当前文件与已保存代码片段是否一致
  dieci review prompt --logic <代码逻辑ID>      # 输出 JSON 评审输入包
  dieci review add --from-json [--json]        # 从 stdin 读取一条评审 JSON
  dieci review list [--logic <代码逻辑ID>] [--json]
  dieci review api [--addr 127.0.0.1:4175]     # 启动评审与注释专用 API
  dieci verify --base <Git基线> [--config <配置路径>] [--json]   # 合并前检查
  dieci ui [--addr 127.0.0.1:4173]             # 启动只读本地查看界面
  dieci version

当前版本处理三层：
- 注释（comment）：由 AI 或调用方现场写入的业务注释，保存在 .dieci/comments.json。
- 代码逻辑描述（kind=logic）：说清一段代码在什么条件下做什么、输入输出、副作用和边界。
- 代码片段：保存工作区文件的实际行范围、代码原文、内容指纹和采集时间。

代码逻辑描述保存在 .dieci/annotations.json，代码片段保存在 .dieci/snippets.json；
向下评审保存在 .dieci/reviews.json，向上评审保存在 .dieci/up-reviews.json。
record 读取工作区当前文件；不读取 Git commit，不修改代码。
check 只检测漂移，不自动更新片段。其他内容写入仍走 CLI。
语义评审由 AI 通过 review 命令读写；页面只读展示结果。
verify 比较基线提交到 HEAD 的代码改动，只使用 Git diff，不在数据里保存 commit。
`

const annotateUsage = `用法：
  dieci annotate add [--kind logic] --title <标题> --body <正文> [--json]
  dieci annotate add --from-json [--json]
  dieci annotate update --id <代码逻辑ID> --title <标题> --body <正文> [--json]
  dieci annotate update --from-json [--json]
  dieci annotate list [--json]
`

const recordUsage = `用法：
  dieci record --logic <代码逻辑ID> --file <工作区相对路径> --start <起始行> --end <结束行>
               [--relation implements|supports|tests|references] [--json]

读取文件的实际行范围（从 1 开始，含首尾），保存代码原文、哈希与采集时间。
--logic 可以重复；每个代码片段至少关联一条 kind=logic 的代码逻辑描述。
不读取 Git commit，不要求文件已提交，不修改代码。
`

const reviewUsage = `用法：
  dieci review prompt --logic <代码逻辑ID>
  dieci review add --from-json [--json]
  dieci review list [--logic <代码逻辑ID>] [--json]
  dieci review api [--addr 127.0.0.1:4175] [--token <令牌>] [--reviewer-name <名字>]

prompt 输出 JSON 评审输入包，只包含当前仍然新鲜的关联代码片段。
add 从 stdin 读取评审 JSON，校验目标、哈希、证据行号后写入 .dieci/reviews.json。
list 显示评审记录；内容或代码变化后的旧评审会标记为待复核。
api 只启动评审输入、写注释、向下评审和向上评审接口，供评审 AI 通过 HTTP 调用。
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

type checkResult struct {
	OK          bool             `json:"ok"`
	GeneratedAt string           `json:"generatedAt,omitempty"`
	Total       int              `json:"total"`
	Fresh       int              `json:"fresh"`
	Changed     int              `json:"changed"`
	Moved       int              `json:"moved"`
	Missing     int              `json:"missing"`
	Unreadable  int              `json:"unreadable"`
	Checks      []snippets.Check `json:"checks,omitempty"`
	Error       string           `json:"error,omitempty"`
}

type updateInput struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Statement string `json:"statement"`
}

type reviewAddResult struct {
	OK     bool            `json:"ok"`
	Review *reviews.Review `json:"review,omitempty"`
	Path   string          `json:"path,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type reviewListResult struct {
	OK      bool            `json:"ok"`
	Total   int             `json:"total"`
	Valid   int             `json:"valid"`
	Stale   int             `json:"stale"`
	Reviews []reviews.State `json:"reviews"`
	Error   string          `json:"error,omitempty"`
}

type reviewPromptResult struct {
	OK     bool            `json:"ok"`
	Prompt *reviews.Prompt `json:"prompt,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type verifyErrorResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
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
	case "check":
		return runCheck(args[1:], stdout, stderr)
	case "review":
		return runReview(args[1:], stdin, stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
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
	case "update":
		return runUpdate(args[1:], stdin, stdout, stderr)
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

func runUpdate(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("annotate update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.String("id", "", "要更新的代码逻辑 ID")
	title := fs.String("title", "", "新标题")
	body := fs.String("body", "", "新代码逻辑描述")
	fromJSON := fs.Bool("from-json", false, `从 stdin 读取 JSON：{"id","title","statement"}`)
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
		fmt.Fprintf(stderr, "dieci: 更新代码逻辑失败：%v\n", err)
		return 1
	}
	var input updateInput
	if *fromJSON {
		if *id != "" || *title != "" || *body != "" {
			return fail(errors.New("--from-json 不能与 --id/--title/--body 同时使用"))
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
		input = updateInput{ID: *id, Title: *title, Statement: *body}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	updated, err := annotations.Update(cwd, input.ID, annotations.AddInput{
		Kind: "logic", Title: input.Title, Statement: input.Statement,
	})
	if err != nil {
		return fail(err)
	}
	if *jsonOut {
		writeJSON(stdout, addResult{
			OK:    true,
			Logic: &updated,
			Path:  annotations.StoreDir + "/" + annotations.StoreFileName,
		})
		return 0
	}
	fmt.Fprintf(stdout, "代码逻辑已更新：%s\n标题：%s\n内容：%s\n更新时间：%s\n文件：%s\n",
		updated.ID, updated.Title, updated.Statement, updated.UpdatedAt,
		annotations.StoreDir+"/"+annotations.StoreFileName)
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

func runReview(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, reviewUsage)
		return 2
	}
	switch args[0] {
	case "prompt":
		return runReviewPrompt(args[1:], stdout, stderr)
	case "add":
		return runReviewAdd(args[1:], stdin, stdout, stderr)
	case "list":
		return runReviewList(args[1:], stdout, stderr)
	case "api":
		return runReviewAPI(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, reviewUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "未知 review 子命令：%s\n\n%s", args[0], reviewUsage)
		return 2
	}
}

func runReviewPrompt(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("review prompt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	logicID := fs.String("logic", "", "代码逻辑 ID")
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
		writeJSON(stdout, reviewPromptResult{OK: false, Error: err.Error()})
		fmt.Fprintf(stderr, "dieci: 生成评审输入失败：%v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	prompt, err := reviews.BuildPrompt(cwd, *logicID)
	if err != nil {
		return fail(err)
	}
	writeJSON(stdout, reviewPromptResult{OK: true, Prompt: &prompt})
	return 0
}

func runReviewAdd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("review add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fromJSON := fs.Bool("from-json", false, "从 stdin 读取评审 JSON")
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
			writeJSON(stdout, reviewAddResult{OK: false, Error: err.Error()})
		}
		fmt.Fprintf(stderr, "dieci: 写入语义评审失败：%v\n", err)
		return 1
	}
	if !*fromJSON {
		return fail(errors.New("review add 需要 --from-json，评审内容从 stdin 读取"))
	}
	var input reviews.Input
	decoder := json.NewDecoder(stdin)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return fail(fmt.Errorf("读取 stdin JSON 失败：%w", err))
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fail(errors.New("stdin JSON 后有多余内容"))
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	review, err := reviews.Add(cwd, input)
	if err != nil {
		return fail(err)
	}
	if *jsonOut {
		writeJSON(stdout, reviewAddResult{
			OK: true, Review: &review, Path: reviews.StoreDir + "/" + reviews.FileName,
		})
		return 0
	}
	fmt.Fprintf(stdout, "语义评审已写入：%s\n代码逻辑：%s\n结论：%s\n评审人：%s/%s\n目标片段：%d\n文件：%s\n",
		review.ID, review.LogicID, review.Verdict,
		review.Reviewer.Type, review.Reviewer.Name, len(review.Targets),
		reviews.StoreDir+"/"+reviews.FileName)
	return 0
}

func runReviewList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("review list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	logicID := fs.String("logic", "", "只显示该代码逻辑的评审")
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
			writeJSON(stdout, reviewListResult{OK: false, Error: err.Error()})
		}
		fmt.Fprintf(stderr, "dieci: 读取语义评审失败：%v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	states, err := reviews.ListStates(cwd, strings.TrimSpace(*logicID))
	if err != nil {
		return fail(err)
	}
	valid := 0
	for _, state := range states {
		if state.Valid {
			valid++
		}
	}
	if *jsonOut {
		writeJSON(stdout, reviewListResult{
			OK: true, Total: len(states), Valid: valid, Stale: len(states) - valid, Reviews: states,
		})
		return 0
	}
	fmt.Fprintf(stdout, "语义评审：%d 条（有效 %d，待复核 %d）\n", len(states), valid, len(states)-valid)
	for _, state := range states {
		status := "有效"
		if !state.Valid {
			status = "待复核"
		}
		fmt.Fprintf(stdout, "[%s] %s 代码逻辑 %s：%s（%s/%s，%s）\n",
			status, state.ID, state.LogicID, state.Verdict,
			state.Reviewer.Type, state.Reviewer.Name, state.CreatedAt)
		if !state.Valid {
			fmt.Fprintf(stdout, "  原因：%s\n", strings.Join(state.Reasons, "；"))
		}
	}
	return 0
}

func runReviewAPI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("review api", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:4175", "评审 API 监听地址，仅允许本机回环地址")
	tokenFlag := fs.String("token", "", "访问令牌；省略时生成本次运行的一次性令牌")
	reviewerName := fs.String("reviewer-name", "review-api", "写入评审记录的评审人名称")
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
	if err := reviewapi.ValidateLoopbackAddr(*addr); err != nil {
		fmt.Fprintf(stderr, "dieci: %v\n", err)
		return 1
	}
	reviewer := strings.TrimSpace(*reviewerName)
	if reviewer == "" {
		fmt.Fprintln(stderr, "dieci: --reviewer-name 不能为空")
		return 1
	}
	token := strings.TrimSpace(*tokenFlag)
	if token == "" {
		generated, err := reviewapi.GenerateToken()
		if err != nil {
			fmt.Fprintf(stderr, "dieci: %v\n", err)
			return 1
		}
		token = generated
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "dieci: %v\n", err)
		return 1
	}
	handler, err := reviewapi.NewHandler(cwd, token, reviewer)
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
	fmt.Fprintf(stdout, "评审 API：http://%s\n", listener.Addr().String())
	fmt.Fprintln(stdout, "获取输入：GET /api/review/prompt?logic=<代码逻辑ID>")
	fmt.Fprintln(stdout, "提交评审：POST /api/review")
	fmt.Fprintln(stdout, "写入注释：POST /api/comment")
	fmt.Fprintln(stdout, "向上评审：POST /api/review/up")
	fmt.Fprintf(stdout, "访问令牌：Bearer %s\n评审人：%s\n只开放这四个接口，按 Ctrl+C 退出。\n", token, reviewer)
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "dieci: 评审 API 服务失败：%v\n", err)
		return 1
	}
	return 0
}

func runCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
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
			writeJSON(stdout, checkResult{OK: false, Error: err.Error()})
		}
		fmt.Fprintf(stderr, "dieci: 检查代码片段失败：%v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	checks, err := snippets.CheckAll(cwd)
	if err != nil {
		return fail(err)
	}
	summary := snippets.SummarizeChecks(checks)
	if *jsonOut {
		writeJSON(stdout, checkResult{
			OK:          true,
			GeneratedAt: time.Now().UTC().Format(time.RFC3339Nano),
			Total:       summary.Total,
			Fresh:       summary.Fresh,
			Changed:     summary.Changed,
			Moved:       summary.Moved,
			Missing:     summary.Missing,
			Unreadable:  summary.Unreadable,
			Checks:      checks,
		})
	} else {
		fmt.Fprintf(stdout, "代码片段检查：%d 个（正常 %d，变化 %d，移动 %d，缺失 %d，无法读取 %d）\n",
			summary.Total, summary.Fresh, summary.Changed, summary.Moved, summary.Missing, summary.Unreadable)
		for _, check := range checks {
			if check.Status == snippets.CheckFresh {
				continue
			}
			location := check.FilePath
			if check.Status == snippets.CheckMoved {
				location = fmt.Sprintf("%s 已移动到 %d-%d 行", check.FilePath, check.CurrentStartLine, check.CurrentEndLine)
			}
			fmt.Fprintf(stdout, "[%s] %s %s：%s\n", check.Status, check.SnippetID, location, check.Message)
		}
	}
	if summary.Fresh != summary.Total {
		return 1
	}
	return 0
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	base := fs.String("base", "", "用于比较的 Git 基线提交")
	configPath := fs.String("config", "", "检查条件配置路径，默认 .dieci/verify.json")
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
			writeJSON(stdout, verifyErrorResult{OK: false, Error: err.Error()})
		}
		fmt.Fprintf(stderr, "dieci: 合并前检查失败：%v\n", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	config, err := verify.LoadConfig(cwd, *configPath)
	if err != nil {
		return fail(err)
	}
	result, err := verify.Run(cwd, *base, config)
	if err != nil {
		return fail(err)
	}
	if *jsonOut {
		writeJSON(stdout, result)
	} else {
		state := "通过"
		if !result.OK {
			state = "未通过"
		}
		fmt.Fprintf(stdout, "合并前检查：%s\n基线：%s（%s）\n本次改动：%d 个文件，%d 行代码\n活动代码逻辑：%d 条，受影响：%d 条\n",
			state, result.Base, result.BaseCommit, result.ChangedFiles, result.ChangedLines,
			result.ActiveLogics, result.AffectedLogics)
		for _, violation := range result.Violations {
			location := ""
			if violation.Path != "" {
				location += " " + violation.Path
				if violation.StartLine > 0 {
					location += fmt.Sprintf(":%d-%d", violation.StartLine, violation.EndLine)
				}
			}
			if violation.LogicID != "" {
				location += " 代码逻辑 " + violation.LogicID
			}
			fmt.Fprintf(stdout, "[%s]%s：%s\n", conditionLabel(violation.Condition), location, violation.Message)
		}
	}
	if !result.OK {
		return 1
	}
	return 0
}

func conditionLabel(condition string) string {
	switch condition {
	case verify.ConditionChangedLinesUncovered:
		return "改动行未记录"
	case verify.ConditionAffectedNoSnippet:
		return "受影响代码逻辑没有当前片段"
	case verify.ConditionReviewMissing:
		return "缺少语义评审"
	case verify.ConditionReviewStale:
		return "语义评审待复核"
	case verify.ConditionReviewNotAccepted:
		return "语义评审不通过"
	default:
		return condition
	}
}

func writeJSON(w io.Writer, value any) {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}
