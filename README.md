# dieci-compiler

Go 命令行工具：把实际写下的代码片段对应到功能说明，再把功能说明挂到业务注释下，并提供给人看的只读本地界面。

当前模型是三层：

```text
代码片段（真实代码原文）
    ↓ 实现 / 支持 / 测试 / 参考
功能说明（kind=feature，说清这段代码做什么）
    ↓ 父注释
业务注释（目标、模块、需求、约束、验收等）
```

代码片段直接读取工作区文件，保存文件路径、起止行、语言、代码原文、SHA-256 和采集时间。**不读取 Git、不保存 commit**，也不调用模型。

当前只保证结构完整、对象存在、关系连通，**不做语义评审**，页面也不会显示“语义一致”之类的结论。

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
  --kind requirement \
  --title "下单前校验金额" \
  --body "金额必须大于零，否则不能创建订单。" \
  --json

dieci annotate add \
  --kind feature \
  --title "校验订单金额" \
  --body "检查金额是否大于零；不大于零时返回错误。" \
  --parent ann-9e5025074d92 \
  --json

dieci record \
  --feature ann-efcf1a9f6f8d \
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

### 写业务注释或功能说明

```sh
dieci annotate add \
  --kind requirement \
  --title "订单金额必须大于零" \
  --body "创建订单前校验金额；小于等于零时返回错误。" \
  --parent ann-9e5025074d92 \
  --json
```

类型：

```text
goal 目标 / module 模块 / requirement 需求 / constraint 约束
scenario 场景 / acceptance 验收 / decision 决策 / note 说明
feature 功能说明
```

层级规则：

- 业务注释可以使用上面除 `feature` 以外的类型，可以没有父注释，也可以有业务父注释。
- `feature` 功能说明**必须**用 `--parent` 指定父注释，不能是顶层节点。
- `feature` 的父注释可以是业务注释，也可以是另一条 `feature`；沿父链向上最终必须到达一条业务注释。
- 业务注释不能挂在 `feature` 下面。
- 父注释必须存在。
- 返回稳定 ID `ann-<12位hex>`。

字段限制：

- 标题：非空，最多 160 字符。
- 正文：非空，最多 20000 字符。

AI 可以用 JSON 输入，避免命令行转义：

```sh
echo '{"kind":"feature","title":"校验订单金额","statement":"金额不大于零时返回失败。","parentId":"ann-9e5025074d92"}' |
  dieci annotate add --from-json --json
```

### 查看注释

```sh
dieci annotate list
dieci annotate list --json
```

终端树形显示会包含创建时间，并在功能说明下列出关联的代码片段：

```text
[功能] ann-efcf1a9f6f8d 校验订单金额（创建 2026-12-28 19:30）
  金额不大于零时返回失败。
  ↳ src/order.go:18-24（go，implements，采集 2026-12-28 19:31）
```

`annotate list --json` 输出业务注释、功能说明和代码片段：

```json
{
  "schemaVersion": 2,
  "annotations": [ ... ],
  "snippets": [ ... ]
}
```

### 收集代码片段

```sh
dieci record \
  --feature ann-efcf1a9f6f8d \
  --file src/order.go \
  --start 18 \
  --end 24 \
  --relation implements \
  --json
```

参数：

- `--feature`：功能说明 ID，必须是 `kind=feature` 且状态为 `active`；可以重复，一次给同一段代码关联多条功能说明。
- `--file`：工作区相对路径。
- `--start`、`--end`：起始行和结束行，从 1 开始，包含首尾。
- `--relation`：`implements`（缺省，实现）/ `supports`（支持）/ `tests`（测试）/ `references`（参考）。
- `--json`：机器可读输出。

`record` 的行为：

- 直接读取当前工作区文件指定行范围，不要求文件已提交，不读取 Git 历史；
- 保存真实代码原文、文件路径、语言、起止行、SHA-256、采集时间；
- 语言按扩展名识别，没有扩展名时为 `text`；
- 拒绝绝对路径、`..` 和 `.dieci/` 内部路径，拒绝二进制或非 UTF-8 文件，拒绝空片段和越界行范围；
- 每个代码片段至少关联一条功能说明，没有功能说明的片段不能入库；
- 相同文件、相同行范围、相同代码哈希再次采集时复用已有片段，只补充新的功能关系；重复关系幂等跳过；
- 代码修改后，即便行范围不变也会生成新片段，旧片段和旧代码原文保留；
- 可以关联挂在嵌套功能说明下的代码，只要该功能说明沿父链能到达业务注释。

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

启动只读本地 Web 面板，打开终端输出的地址（默认 `http://127.0.0.1:4173`）。

页面有“注释树”和“关系图”两个视图。

#### 注释树

- 左侧按父子层级展示业务注释和功能说明，可以搜索标题、正文、ID、功能说明、代码原文、文件路径；
- 搜索会同时匹配并保留匹配项的上层路径；
- 右侧显示类型、状态、完整正文、创建时间、更新时间；
- 上级、下级注释可以点击跳转；
- 功能说明节点展示关联的代码片段：文件路径、起止行、语言、关系类型、代码原文、采集时间、关联时间和代码哈希；
- 业务注释只展示下级功能说明，不直接挂代码片段。

#### 关系图

从左到右三列：

```text
① 业务注释  →  ② 功能说明  →  ③ 代码片段
```

- 业务注释和功能说明按树形顺序排列；
- 每个功能说明连接到它最近的业务注释祖先；
- 每条代码关系连接功能说明和代码片段，连线上标出实现、支持、测试或参考；
- 点击注释节点打开详细说明，点击代码片段节点查看完整代码、哈希、采集时间和关联功能；
- 图中不出现 Git commit。

顶部统计：

- 注释总数；
- 功能说明数量；
- 已关联代码片段的功能说明数量；
- 未关联代码片段的功能说明数量；
- 代码片段数量。

该界面：

- 只读，不提供编辑、收集、审批或删除；
- 只能绑定本机回环地址（127.0.0.1、::1、localhost），拒绝 0.0.0.0 等对外地址；
- 每次打开或刷新从本地 JSON 读取，不维护额外数据库或缓存；
- 不参与强制链。

## 强制规则

1. 代码片段必须真实存在：来源文件行范围存在，保存的代码原文非空，并带路径、语言、行号、哈希和采集时间。
2. 每个代码片段至少关联一条 `kind=feature` 的功能说明。
3. 每条功能说明必须有父注释，且沿父链能到达一条业务注释。
4. 业务注释不能挂在功能说明下。
5. 注释和功能说明的每次新增都写入创建时间；关系写入建立时间；片段写入采集时间。
6. 不保存、不展示 Git commit，不依赖 Git。

## 数据文件

### `.dieci/annotations.json`

保存业务注释和功能说明，当前 `schemaVersion` 为 2，也能读取旧的 schemaVersion 1 文件并在写入时升级。

```json
{
  "schemaVersion": 2,
  "annotations": [
    {
      "id": "ann-9e5025074d92",
      "kind": "requirement",
      "title": "下单前校验金额",
      "statement": "金额必须大于零。",
      "status": "active",
      "createdAt": "2026-12-28T11:30:00Z",
      "updatedAt": "2026-12-28T11:30:00Z"
    },
    {
      "id": "ann-efcf1a9f6f8d",
      "kind": "feature",
      "title": "校验订单金额",
      "statement": "金额不大于零时返回失败。",
      "parentId": "ann-9e5025074d92",
      "status": "active",
      "createdAt": "2026-12-28T11:31:00Z",
      "updatedAt": "2026-12-28T11:31:00Z"
    }
  ]
}
```

### `.dieci/snippets.json`

保存代码片段原文和功能关系。

```json
{
  "schemaVersion": 1,
  "snippets": [
    {
      "id": "snip-123456789abc",
      "filePath": "src/order.go",
      "language": "go",
      "startLine": 18,
      "endLine": 24,
      "codeText": "if amount <= 0 {\n    return errors.New(\"金额必须大于 0\")\n}",
      "codeHash": "64位SHA-256",
      "capturedAt": "2026-12-28T11:32:00Z",
      "features": [
        {
          "annotationId": "ann-efcf1a9f6f8d",
          "relation": "implements",
          "createdAt": "2026-12-28T11:32:00Z"
        }
      ]
    }
  ]
}
```

`features` 不能为空；每个 `annotationId` 必须指向真实存在的 `kind=feature` 注释。

## 可靠性

- 写入前校验字段、层级、父链、文件路径、行范围、文本编码和关系类型。
- 注释库和片段库各自使用文件锁、临时文件、`fsync`、原子重命名，写入后重新解析复核。
- 并发测试覆盖注释 24 路、代码片段 8 路，无丢失、无重复 ID。
- 损坏 JSON、未知字段、非法路径、空片段、越界范围、二进制文件都会报错，不改原文件。
- 读取失败不会自动重建覆盖。

## 现在不做的内容

- 语义评审、一致性结论、矛盾检测、过期标记；
- 自动监测文件变化或定时刷新代码片段；
- 删除、移动、修改已有注释和片段；
- 函数级或 AST 分析；片段粒度由调用方用文件行范围决定；
- Git hook、CI、提交强制校验、commit 关联；
- SQLite、模型调用；
- Web 端的写操作或审批。

## 目录结构

```text
cmd/dieci/main.go                    CLI 入口
internal/annotations/                业务注释与功能说明的模型、校验、存储、树形显示
internal/snippets/                   代码片段采集、行范围读取、功能关系、存储
internal/cli/                        命令解析与 JSON/文本输出
internal/webui/                      只读本地面板（内嵌 HTML/CSS/JS）、关系图与数据 API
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

- 业务注释、功能说明、父子层级、feature 必须能追到业务注释、业务注释不能挂在功能说明下；
- 注释追加的并发和损坏保护；
- 代码片段读取真实行范围、代码原文、SHA-256、语言、时间；
- 片段必须关联功能说明，只能关联 `kind=feature`；
- 非法路径、越界行范围、空片段、二进制和非 UTF-8 拒绝；
- 同一片段复用、幂等、多功能关联、嵌套功能；
- 代码修改后生成新片段并保留旧原文；
- 片段库损坏不覆盖、并发记录不丢片段、片段指向非功能说明时读取报错；
- CLI 参数、JSON、树形显示、关系图页面标记与只读接口。

## 许可证

MIT
