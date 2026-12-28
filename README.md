# dieci-compiler

Go 命令行工具：收集 AI 写的结构化注释，记录注释与 Git 中代码文件的关系，并提供给人看的只读本地面板。

代码正文由 Git 保存，本工具不复制代码内容；当前只做**注释收集、Git 文件引用收集、注释—代码关系记录与查看**。不校验 Git 提交，不做 hook / CI，不调用模型。

## 构建

需要 Go 1.24+ 和本机 Git（仅 `record` 使用）。

```sh
go build -o dieci.exe ./cmd/dieci      # Windows
go build -o dieci ./cmd/dieci          # Linux / macOS
```

## 命令

### 初始化

```sh
dieci init
```

创建 `.dieci/annotations.json`。重复执行保持已有内容；损坏文件不覆盖。

### 写注释

```sh
dieci annotate add \
  --kind requirement \
  --title "订单金额必须大于零" \
  --body "创建订单前校验金额；小于等于零时返回错误。" \
  --parent ann-9e5025074d92
```

类型：

```text
goal 目标 / module 模块 / requirement 需求 / constraint 约束
scenario 场景 / acceptance 验收 / decision 决策 / note 说明
```

字段限制：

- 标题：非空，最多 160 字符。
- 正文：非空，最多 20000 字符。
- 父注释必须存在。
- 返回稳定 ID `ann-<12位hex>`。

AI 可用 JSON 输入避免命令行转义：

```sh
echo '{"kind":"requirement","title":"标题","statement":"正文","parentId":""}' |
  dieci annotate add --from-json --json
```

### 查看注释

```sh
dieci annotate list
dieci annotate list --json
```

树形显示时，每个注释正文下会显示关联的代码引用，例如：

```text
[需求] ann-efcf1a9f6f8d 层级与保存
  支持父子层级，写入不能丢。
  ↳ src/order.go @ a1b2c3d（implements，42 行）
```

`--json` 输出：

```json
{
  "schemaVersion": 1,
  "annotations": [ ... ],
  "bindings": [ ... ]
}
```

### 收集代码并建立关系

前提：代码已经提交到 Git，并且工作区里该文件没有未提交改动。

```sh
dieci record --annotation ann-efcf1a9f6f8d \
  --file src/order.go \
  --file src/order_test.go \
  --relation implements
```

参数：

- `--annotation`：已存在的 active 注释 ID。
- `--file`：Git HEAD 中的已跟踪文件，仓库相对路径；可重复。
- `--relation`：`implements`（缺省）/ `supports` / `tests` / `references`。
- `--json`：机器可读输出。

`record` 不修改代码、不创建 commit、不读工作区内容：

- 要求当前目录是 Git 仓库根目录；
- 文件必须已被 Git 跟踪；
- 文件相对 HEAD 必须没有未提交改动（已暂存或未暂存都拒绝）；
- 从 Git HEAD 读取文件内容，计算 SHA-256、字节数、行数（二进制为 null）、text/binary；
- 写入 `.dieci/bindings.json`。

同一 `(annotationId, commitSha, path, relation)` 重复执行会幂等跳过。修改文件并提交新 commit 后再次 `record`，会保留旧 commit 的关系并新增一条关系。

### 版本

```sh
dieci version
```

### 人的只读界面

```sh
dieci ui
dieci ui --addr 127.0.0.1:5000
```

启动只读本地 Web 面板，打开终端输出的地址（默认 `http://127.0.0.1:4173`）。

页面显示：

- 左侧按父子层级组织的注释树，可搜索注释、正文、文件路径或提交；
- 右侧注释类型、稳定 ID、标题、完整正文、状态、创建/更新时间；
- 上级、下级注释可点击跳转；
- 每条注释的代码关系：文件路径、implements/supports/tests/references、Git commit 短码、行数/二进制、字节数、内容哈希和绑定 ID；
- 顶部统计：注释数、有代码关系的注释数、未关联代码注释数、代码关系数。

该界面：

- 只读，不提供编辑、绑定、审批或删除；
- 只能绑定本机回环地址（127.0.0.1、::1、localhost），拒绝 0.0.0.0 等对外地址；
- 每次打开/刷新从本地 JSON 读取，不维护额外数据库或缓存；
- 不参与强制链。

## 数据文件

### `.dieci/annotations.json`

```json
{
  "schemaVersion": 1,
  "annotations": [
    {
      "id": "ann-9e5025074d92",
      "kind": "goal",
      "title": "注释收集",
      "statement": "可靠收集 AI 写的结构化注释。",
      "status": "active",
      "createdAt": "2026-12-28T09:33:07.9106342Z",
      "updatedAt": "2026-12-28T09:33:07.9106342Z"
    }
  ]
}
```

### `.dieci/bindings.json`

```json
{
  "schemaVersion": 1,
  "bindings": [
    {
      "id": "bind-123456789abc",
      "annotationId": "ann-9e5025074d92",
      "commitSha": "a1b2c3d...40位或64位Git对象格式...",
      "path": "src/order.go",
      "relation": "implements",
      "contentSha256": "64位SHA-256",
      "byteLen": 1234,
      "lineCount": 42,
      "binary": false,
      "createdAt": "2026-12-28T09:40:00Z"
    }
  ]
}
```

二进制文件没有 `lineCount`，`binary` 为 `true`。

## 可靠性

- 写入前校验所有字段、父注释/注释 ID、Git 文件状态与路径。
- 注释库和绑定库各自使用文件锁 + 临时文件 + `fsync` + 原子重命名，写后重新解析复核。
- 并发追加测试覆盖注释 24 路、绑定 16 路，无丢失、无重复 ID。
- 非法注释、未提交/未跟踪文件、损坏 JSON、未知字段都会报错，不改原文件。
- 读取失败不会自动重建覆盖。

## 第一版不做的内容

- Git hook、pre-commit、CI required check；
- 提交强制校验；
- 行级/函数级/AST 绑定；当前绑定到整个文件；
- 注释修改、删除、审批、版本历史；
- 代码正文保存（Git 已是真相）；
- SQLite、模型调用；
- Web 端的写操作或审批。

## 目录结构

```text
cmd/dieci/main.go                    CLI 入口
internal/annotations/                注释模型、校验、存储、树
internal/bindings/                   注释—代码绑定模型、校验、存储
internal/gitx/                       Git 仓库/HEAD/已提交文件读取
internal/codebind/                   record 用例
internal/cli/                        命令解析
internal/webui/                     只读本地面板（内嵌 HTML/CSS/JS）与数据 API
internal/annotations/store_test.go
internal/bindings/store_test.go
internal/codebind/record_test.go
internal/cli/cli_test.go
internal/webui/webui_test.go
```

## 测试

```sh
go test ./...
go vet ./...
```

覆盖：注释增查与层级、并发追加、损坏保护；Git HEAD 文件收集、内容 SHA-256/行数/二进制判定、幂等、历史关系保留；未提交/未跟踪/越界路径/不存在注释/非法关系的拒绝；CLI 参数、JSON、树形关联显示与退出码；只读面板数据、回环地址限制与未初始化提示。

## 许可证

MIT
