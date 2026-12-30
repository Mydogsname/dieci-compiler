# dieci-compiler

Go 命令行工具：记录**代码逻辑描述**和**真实代码片段**，并提供一个给人看的只读本地面板。

当前版本只保留两层：

```text
代码逻辑描述（kind=logic）
    ↓ 实现 / 支持 / 测试 / 参考
代码片段（真实代码原文）
```

业务注释、业务层级和 `feature` 类型已从当前版本移除。以后做语义核对时，会重新引入业务注释，并按“向上核对业务语义、向下核对代码片段”的方向建立独立评审关系；当前不做语义评审。

- 代码逻辑描述用完整句子说明**这段代码在什么条件下做什么**，包括输入输出、状态变化、异常和边界。
- 代码片段直接读取工作区文件，保存文件路径、起止行、语言、代码原文、SHA-256 和采集时间。
- 不读取 Git、不保存 commit，也不调用模型。
- 当前只保证对象存在、关系完整；**不判断文字是否真的符合代码**。

> **给 AI / 自动化代理：** 操作本工具前先读 [AI_README.md](AI_README.md)。其中固定了命令、数据约束、禁止事项和当前未实现的能力。

## 构建

需要 Go 1.24+，不需要 Git。

```sh
go build -o dieci.exe ./cmd/dieci      # Windows
go build -o dieci ./cmd/dieci          # Linux / macOS
```

## 快速开始

```sh
dieci init

dieci annotate add \
  --title "校验订单金额" \
  --body "读取金额；小于等于零时返回 false，否则返回 true。" \
  --json

dieci record \
  --logic ann-9e5025074d92 \
  --file src/order.go \
  --start 18 \
  --end 24 \
  --relation implements \
  --json

dieci annotate list
dieci ui
```

## 命令

### 初始化

```sh
dieci init
```

创建 `.dieci/annotations.json`。重复执行保持已有内容；损坏文件不覆盖。

### 写代码逻辑描述

```sh
dieci annotate add \
  --title "校验订单金额" \
  --body "读取金额；小于等于零时返回 false，否则返回 true。" \
  --json
```

参数：

- `--kind`：可省略，当前只支持 `logic`。
- `--title`：标题，非空，最多 160 字符。
- `--body`：正文，非空，最多 20000 字符。写代码实际行为，不写业务动机，也不复述代码语法。
- `--json`：机器可读输出。

代码逻辑描述之间没有父子层级，也不需要指定父注释。返回稳定 ID `ann-<12位hex>`。

AI 可以用 JSON 输入：

```sh
echo '{"title":"校验订单金额","statement":"读取金额；小于等于零时返回 false，否则返回 true。"}' |
  dieci annotate add --from-json --json
```

### 查看代码逻辑

```sh
dieci annotate list
dieci annotate list --json
```

终端会显示每条代码逻辑、创建时间和关联的代码片段：

```text
代码逻辑（1 条，代码片段 1 个）

[代码逻辑] ann-efcf1a9f6f8d 校验订单金额（创建 2026-12-28 19:30）
  读取金额；小于等于零时返回 false，否则返回 true。
  ↳ src/order.go:18-24（go，implements，采集 2026-12-28 19:31）
```

`annotate list --json` 输出：

```json
{
  "schemaVersion": 3,
  "annotations": [ ... ],
  "snippets": [ ... ]
}
```

### 收集代码片段

```sh
dieci record \
  --logic ann-efcf1a9f6f8d \
  --file src/order.go \
  --start 18 \
  --end 24 \
  --relation implements \
  --json
```

参数：

- `--logic`：代码逻辑 ID，必须是 `kind=logic` 且状态为 `active`；可以重复，一次给同一段代码关联多条代码逻辑。
- `--file`：工作区相对路径。
- `--start`、`--end`：起始行和结束行，从 1 开始，包含首尾。
- `--relation`：`implements`（缺省，实现）/ `supports`（支持）/ `tests`（测试）/ `references`（参考）。
- `--json`：机器可读输出。

`record` 的行为：

- 直接读取当前工作区文件指定行范围，不要求文件已提交，不读取 Git 历史；
- 保存真实代码原文、文件路径、语言、起止行、SHA-256、采集时间；
- 语言按扩展名识别，没有扩展名时为 `text`；
- 拒绝绝对路径、`..` 和 `.dieci/` 内部路径，拒绝二进制或非 UTF-8 文件，拒绝空片段和越界行范围；
- 每个代码片段至少关联一条代码逻辑描述，没有归属的片段不能入库；
- 相同文件、相同行范围、相同代码哈希再次采集时复用已有片段，只补充新的代码逻辑关系；重复关系幂等跳过；
- 代码修改后，即便行范围不变也会生成新片段，旧片段和旧代码原文保留。

**当前文件变化后不会自动更新旧片段。** 修改代码后需要再次执行 `record`，生成一条新的真实代码快照。

### 版本

```sh
dieci version
```

### 人的只读界面

```sh
dieci ui
dieci ui --addr 127.0.0.1:5000
```

启动只读本地 Web 面板，默认地址 `http://127.0.0.1:4173`。

页面有“代码逻辑”和“关系图”两个视图。

#### 代码逻辑

- 左侧列出全部代码逻辑，可以搜索标题、正文、ID、代码原文、文件路径、语言或关系类型；
- 右侧显示类型、ID、标题、完整正文、状态、创建时间、更新时间；
- 页面列出该代码逻辑关联的代码片段：文件路径、起止行、语言、关系类型、代码原文、采集时间和关联时间、内容指纹和片段 ID；
- 已关联和未关联代码片段的代码逻辑都会明确显示。

#### 关系图

从左到右两列：

```text
① 代码逻辑  →  ② 代码片段
```

- 每条代码关系连接一条代码逻辑和一段真实代码；
- 连线上标出实现、支持、测试或参考；
- 点击代码逻辑节点打开详细说明，点击代码片段节点查看完整代码、哈希、采集时间和关联的代码逻辑；
- 图中不出现 Git commit，也不出现业务注释或业务列。

顶部统计：代码逻辑数量、有代码片段的代码逻辑数量、未关联代码片段的代码逻辑数量、代码片段数量。

该界面：

- 只读，不提供编辑、采集、审批或删除；
- 只能绑定本机回环地址（127.0.0.1、::1、localhost），拒绝 0.0.0.0 等对外地址；
- 每次打开或刷新从本地 JSON 读取，不维护额外数据库或缓存；
- 不参与强制链。

## 强制规则

1. 代码片段必须真实存在：来源文件行范围存在，保存的代码原文非空，并带路径、语言、行号、哈希和采集时间。
2. 每个代码片段至少关联一条 `kind=logic` 的代码逻辑描述。
3. 代码片段只能关联真实存在且状态为 `active` 的代码逻辑描述。
4. 代码逻辑描述没有父子层级，也不与业务注释建立关系。
5. 代码逻辑、代码片段和关系都带创建或采集时间。
6. 不保存、不展示 Git commit，不依赖 Git。

## 数据文件

当前版本的存储格式与 v0.4 不兼容，不会自动迁移旧的业务注释和 `feature` 数据。

### `.dieci/annotations.json`

保存代码逻辑描述，当前 `schemaVersion` 为 3。

```json
{
  "schemaVersion": 3,
  "annotations": [
    {
      "id": "ann-9e5025074d92",
      "kind": "logic",
      "title": "校验订单金额",
      "statement": "读取金额；小于等于零时返回 false，否则返回 true。",
      "status": "active",
      "createdAt": "2026-12-28T11:30:00Z",
      "updatedAt": "2026-12-28T11:30:00Z"
    }
  ]
}
```

### `.dieci/snippets.json`

保存代码片段原文和代码逻辑关系，当前 `schemaVersion` 为 2。

```json
{
  "schemaVersion": 2,
  "snippets": [
    {
      "id": "snip-123456789abc",
      "filePath": "src/order.go",
      "language": "go",
      "startLine": 18,
      "endLine": 24,
      "codeText": "if amount <= 0 {\n    return false\n}\nreturn true",
      "codeHash": "64位SHA-256",
      "capturedAt": "2026-12-28T11:32:00Z",
      "logics": [
        {
          "logicId": "ann-9e5025074d92",
          "relation": "implements",
          "createdAt": "2026-12-28T11:32:00Z"
        }
      ]
    }
  ]
}
```

`logics` 不能为空；每个 `logicId` 必须指向真实存在的 `kind=logic` 描述。

## 可靠性

- 写入前校验字段、路径、行范围、文本编码、内容指纹和关系类型。
- 代码逻辑库和片段库各自使用文件锁、临时文件、`fsync`、原子重命名，写入后重新解析复核。
- 并发测试覆盖代码逻辑 24 路、代码片段 8 路，无丢失、无重复 ID。
- 损坏 JSON、未知字段、旧格式、非法路径、空片段、越界范围、二进制文件都会报错，不改原文件。
- 读取失败不会自动重建覆盖。

## 当前不做

- 语义核对：不判断代码逻辑描述是否真的符合代码片段，也不判断业务语义；
- 业务注释、业务层级和向上的语义关联；
- 自动监测文件变化或定时刷新代码片段；
- 删除、移动、修改已有代码逻辑和代码片段；
- 函数级或 AST 分析；片段粒度由调用方用文件行范围决定；
- Git hook、CI、提交强制校验、commit 关联；
- SQLite、模型调用；
- Web 端的写操作或审批。

## 目录结构

```text
cmd/dieci/main.go                    CLI 入口
internal/annotations/                代码逻辑的模型、校验、存储、列表显示
internal/snippets/                   代码片段采集、行范围读取、代码逻辑关系、存储
internal/cli/                        命令解析与 JSON/文本输出
internal/webui/                      只读本地面板（内嵌 HTML/CSS/JS）、两列关系图与数据 API
internal/annotations/store_test.go
internal/snippets/record_test.go
internal/cli/cli_test.go
internal/webui/webui_test.go
```

## 测试

```sh
go test ./...
go vet ./...
```

覆盖：

- 代码逻辑新增、字段校验、旧业务格式拒绝、并发追加和损坏保护；
- 代码片段读取真实行范围、代码原文、SHA-256、语言、时间；
- 片段必须关联代码逻辑，只能关联 `kind=logic`；
- 非法路径、越界行范围、空片段、二进制和非 UTF-8 拒绝；
- 同一片段复用、幂等、多代码逻辑关联；
- 代码修改后生成新片段并保留旧原文；
- 片段库损坏不覆盖、并发记录不丢片段、片段指向不存在代码逻辑时读取报错；
- CLI 参数、JSON、列表显示、关系图页面标记与只读接口。

## 许可证

MIT
