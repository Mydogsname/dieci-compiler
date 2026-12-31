# dieci-compiler

[English](README.md) | **简体中文**

让代码和“它应该做什么”保持一致。

dieci 记录**代码逻辑**描述，采集真实代码片段作为证据，由独立 AI 评审提交逐条、**证据支撑的评审**结论。在配置启用时，`dieci verify` 是**合并门禁**：合并前按项目配置检查受影响的代码逻辑是否有新鲜的片段证据和可接受的语义评审。这套流程用来发现描述与代码之间的**语义漂移**，也是本项目的 **AI 代码评审**流程。

dieci 不检测 AI 生成的代码，也不是由工具自动判断描述与代码是否一致：评审结论由独立评审提交，`dieci verify` 在配置启用时依据这些结论和配置的检查条件把关。dieci 不会自动调用模型，本地页面只读。

## 30 秒快速开始

```sh
dieci init
dieci annotate add --title "校验订单金额" --body "读取金额；金额大于零时返回 true，否则返回 false。" --json
dieci record --logic ann-... --file src/order.go --start 3 --end 5 --relation implements --json
dieci check --json
dieci review prompt --logic ann-...
```

执行上面的 record 后，`dieci check --json` 的实际输出如下（有删减）：

```json
{
  "ok": true,
  "generatedAt": "2026-12-31T02:08:30Z",
  "total": 1,
  "fresh": 1,
  "changed": 0,
  "moved": 0,
  "missing": 0,
  "unreadable": 0,
  "checks": [
    { "snippetId": "snip-695e00006f02", "filePath": "src/order.go", "status": "fresh" }
  ]
}
```

## 两个用户入口

| 用户 | 使用方式 | 能做什么 |
|---|---|---|
| AI 用户 | `dieci` CLI、`dieci review api`、`--json`、[AI_README.md](AI_README.md)（AI 操作指南，当前为中文） | 写注释、写和改代码逻辑、采集代码片段、查漂移、提交向下和向上评审、运行合并前检查 |
| 人用户 | 本地只读页面 `dieci ui`、本 README | 浏览代码逻辑、代码原文、带实现字符占比的业务注释、关系、漂移、评审结论和证据 |

当前**人侧页面只做展示**，不提供编辑、采集、评审提交或审批。代码逻辑和代码片段写入通过 CLI；注释和向上评审也可以通过评审 API 写入。需要哪些检查条件、允许哪些评审结论，由项目配置决定。

## 当前模型

```text
注释（业务注释，按需现场写入）
    ↕ 向上评审（注释 ↔ 代码逻辑描述）
代码逻辑描述（kind=logic）
    ├── 代码片段（真实代码原文、路径、起止行、SHA-256、采集时间）
    └── 语义评审（代码逻辑描述 ↔ 当前代码片段，向下核对）
```

- 注释通过评审 API 按需写入并保存在 `.dieci/comments.json`；向上评审单独保存在 `.dieci/up-reviews.json`。
- 只有向上评审（注释 ↔ 代码逻辑描述）和向下评审（代码逻辑描述 ↔ 代码）都通过，三层才一致。向上评审目前不参与 `verify` 或只读界面门禁。
- `verify` 目前只检查代码片段新鲜度和向下语义评审。
- 不把 Git commit 当作注释关系数据。
- `record` 不读取 Git；`verify` 只用 Git diff 获取本次改动范围。
- 不自动调用模型。
- 关系只表示“已建立关联”，不自动等于“语义一致”。

## 构建

需要 Go 1.24+。核心写入和查看不需要 Git；`verify` 和 CI 检查需要 Git。

```sh
go build -o dieci.exe ./cmd/dieci      # Windows
go build -o dieci ./cmd/dieci          # Linux / macOS
```

## 快速开始

```sh
dieci init

dieci annotate add \
  --title "校验订单金额" \
  --body "读取金额；金额大于零时返回 true，否则返回 false。" \
  --json

dieci record \
  --logic ann-9e5025074d92 \
  --file src/order.go \
  --start 3 \
  --end 5 \
  --relation implements \
  --json

dieci check --json
dieci annotate list
dieci ui
```

## 命令

### 初始化

```sh
dieci init
```

创建 `.dieci/annotations.json`。重复执行保持已有内容；损坏或旧格式文件不会被覆盖。

### 写代码逻辑

```sh
dieci annotate add \
  --title "校验订单金额" \
  --body "读取金额；金额大于零时返回 true，否则返回 false。" \
  --json
```

- 当前只支持 `kind=logic`，`--kind` 可省略。
- 没有父子层级，不接受 `--parent`。
- `--title` 最多 160 字符；`--body` 最多 20000 字符。
- 支持从 stdin 读取 JSON：

```sh
echo '{"title":"校验订单金额","statement":"读取金额；金额大于零时返回 true，否则返回 false。"}' |
  dieci annotate add --from-json --json
```

### 修改代码逻辑

```sh
dieci annotate update \
  --id ann-9e5025074d92 \
  --title "校验订单金额" \
  --body "金额小于等于零时返回 false，否则返回 true。" \
  --json
```

或者：

```sh
echo '{"id":"ann-9e5025074d92","title":"新标题","statement":"新描述"}' |
  dieci annotate update --from-json --json
```

- 保留 ID、类型、状态和创建时间；更新更新时间。
- 描述变化后旧语义评审自动失效。
- 标题、正文为空或不存在的 ID 会被拒绝。

### 查看代码逻辑

```sh
dieci annotate list
dieci annotate list --json
```

`dieci annotate list` 的文本输出包含创建时间、完整正文和关联代码片段的位置；`--json` 输出 `schemaVersion`、`annotations` 和 `snippets`（有删减）：

```json
{
  "schemaVersion": 3,
  "annotations": [
    {
      "id": "ann-9e5025074d92",
      "kind": "logic",
      "title": "校验订单金额",
      "statement": "读取金额；金额大于零时返回 true，否则返回 false。",
      "status": "active",
      "createdAt": "2026-12-30T10:00:00Z",
      "updatedAt": "2026-12-30T10:00:00Z"
    }
  ],
  "snippets": [
    {
      "id": "snip-123456789abc",
      "filePath": "src/order.go",
      "startLine": 3,
      "endLine": 5,
      "logics": [
        { "logicId": "ann-9e5025074d92", "relation": "implements" }
      ]
    }
  ]
}
```

### 采集代码片段

```sh
dieci record \
  --logic ann-efcf1a9f6f8d \
  --file src/order.go \
  --start 18 \
  --end 24 \
  --relation implements \
  --json
```

- `--logic`：`kind=logic` 且状态为 `active` 的代码逻辑 ID；可重复。
- `--file`：工作区相对路径；拒绝绝对路径、`..`、`.dieci` 内部路径。
- `--start`、`--end`：从 1 开始，包含首尾。
- `--relation`：`implements`（缺省）/ `supports` / `tests` / `references`。
- 文件必须存在、是普通文件、可作为 UTF-8 文本读取；二进制、空片段、越界范围会被拒绝。
- 相同文件、行范围和代码哈希会复用旧片段并补充新的逻辑关系；重复关系会跳过。
- 代码内容变化后，即使行范围不变也会创建新片段；旧片段和原文保留。
- 当前不会自动更新旧片段；代码改了要重新采集。

### 检查代码是否漂移

```sh
dieci check
dieci check --json
```

只读检查当前工作区与已保存片段是否一致，不修改任何文件。

状态：

- `fresh`：当前文件对应位置仍等于保存的代码；
- `changed`：内容变了；
- `moved`：相同内容出现在其他行；
- `missing`：文件不存在；
- `unreadable`：不是普通文件、读取失败或不是 UTF-8 文本。

全部正常时退出码为 `0`；存在任何非 `fresh` 时为 `1`。已过期片段在核对中只作为历史，不再作为当前代码目标；要重新作为当前证据，必须先重新采集。

### 语义评审

评审关注“代码逻辑描述是否说中了真实代码”，不是简单的已关联。

#### 生成评审输入

```sh
dieci review prompt --logic ann-efcf1a9f6f8d
```

总是输出 JSON。内容包括：

- 代码逻辑的标题、正文和内容哈希；
- 当前仍然新鲜的关联代码片段（id、路径、行范围、原文、哈希、关系）；
- 评审说明。

如果代码逻辑没有当前可用片段，命令失败并要求先重新采集。

#### 提交评审

```sh
dieci review add --from-json --json
```

从 stdin 读取评审 JSON。AI 根据 prompt 输出和真实代码填写：

- `claims`：从描述拆出的逐条行为断言；
- 每条断言的状态：`supported` / `contradicted` / `insufficient`；
- 代码证据：`snippetId`、源文件绝对起止行；
- `missingBehaviors`：代码里有、描述里没写的重要行为；
- `reviewer`：`ai` 或 `human` 和名字；
- 可选 `summary`。

约束：

- `targets` 必须覆盖当前所有新鲜关联片段；
- `logicHash` 必须匹配当前描述，描述变化后需重新获取 prompt；
- `supported`、`contradicted` 必须有证据；`missingBehaviors` 每一必须有证据；
- 证据行号必须落在目标片段范围内；`quote` 由工具从真实代码自动截取；
- 工具按断言和遗漏计算结论；如果提交时填了 `verdict`，必须与计算结果一致。

结论：

| 结论 | 含义 |
|---|---|
| `consistent` | 所有断言有证据，没有重要遗漏，也没有矛盾 |
| `partial` | 已写的断言有证据，但代码中还有重要行为没有写进描述 |
| `contradictory` | 至少一条断言与代码矛盾 |
| `insufficient` | 有断言证据不足，无法判断 |

#### 查看评审

```sh
dieci review list
dieci review list --logic ann-efcf1a9f6f8d --json
```

每条评审带：

- 是否仍有效 `valid` 和原因 `reasons`；
- 评审人、时间、目标和结论；
- 每个断言的证据、引用代码和遗漏行为。

旧评审不会删除。代码逻辑描述、关联片段集合或代码快照变化后，旧评审显示 `valid: false`，必须重新评审。

### 评审 API

给评审 AI 提供一个用于评审闭环的本地 HTTP API：读取评审输入、写注释、提交向下评审和提交向上评审。它不提供用户账号、角色登记，也不提供代码、代码逻辑或代码片段的写入接口。

```sh
dieci review api --addr 127.0.0.1:4175 --reviewer-name external-reviewer
```

省略 `--addr` 时默认 `127.0.0.1:4175`。启动时会打印访问令牌；也可以用 `--token <令牌>` 固定本次运行的令牌。`--reviewer-name` 省略时使用 `review-api`。API 只监听本机回环地址，监听非回环地址会被拒绝。API 从当前工作区读取项目数据；注释写入当前项目的 `.dieci/comments.json`，向下评审写入 `.dieci/reviews.json`，向上评审写入 `.dieci/up-reviews.json`，不使用数据库。

接口有四个，都需要请求头：

```text
Authorization: Bearer <token>
```

1. 获取某条代码逻辑的评审输入：

   ```sh
   curl -H "Authorization: Bearer <token>" \
     "http://127.0.0.1:4175/api/review/prompt?logic=ann-..."
   ```

   返回和 `dieci review prompt` 相同的 JSON 输入包，只包含该代码逻辑的描述和当前新鲜的关联片段。

2. 提交评审：

   ```sh
   curl -X POST \
     -H "Authorization: Bearer <token>" \
     -H "Content-Type: application/json" \
     --data-binary @review.json \
     http://127.0.0.1:4175/api/review
   ```

   请求体是 `dieci review add` 使用的评审 JSON。`reviewer` 不需要填写，API 会使用启动时 `--reviewer-name` 指定的评审人和类型 `ai`；请求里提交的 `reviewer` 会被 API 覆盖。

3. 写注释：

   ```sh
   curl -X POST \
     -H "Authorization: Bearer <token>" \
     -H "Content-Type: application/json" \
     --data-binary '{"logicId":"ann-...","text":"..."}' \
     http://127.0.0.1:4175/api/comment
   ```

   请求体只有 `logicId` 和 `text`。`logicId` 必须指向存在、`kind=logic` 且 active 的代码逻辑；`text` 允许为空，最多 20000 个 Unicode 字符。注释保存在 `.dieci/comments.json`，成功返回 `{"ok":true,"comment":{...}}`；用返回的 `comment.id`（`cmt-...`）提交向上评审。

4. 提交向上评审：

   ```sh
   curl -X POST \
     -H "Authorization: Bearer <token>" \
     -H "Content-Type: application/json" \
     --data-binary '{"logicId":"ann-...","commentId":"cmt-...","result":"consistent"}' \
     http://127.0.0.1:4175/api/review/up
   ```

   请求体只有这三个字段。`commentId` 必须存在且属于 `logicId`；`result` 只能是 `consistent`、`partial`、`contradictory`、`insufficient` 之一。API 会计算 `logicHash` 和 `commentHash`，把 `reviewer` 强制设为 `{"type":"ai","name":"<reviewer-name>"}`，把记录追加到 `.dieci/up-reviews.json`，并返回 `{"ok":true,"review":{...},"path":".dieci/up-reviews.json"}`。

注释可以由 AI 或调用方现场写入。向上评审只核对“注释 ↔ 代码逻辑描述”；向下评审核对“代码逻辑描述 ↔ 代码”。只有两种评审都通过，三层才一致。向上评审目前不参与 `verify`/UI 门禁，dieci 也不强制任何 AI 行为：想用就自行调用和适配。

这个 API 不提供：评审历史、评审列表、源码整文件读取、代码逻辑写入、代码片段采集、Git 操作或页面接口。拿到令牌的评审 AI 只能通过这四个接口读取评审输入、写注释和提交向下或向上评审。注释和评审记录都是追加写入，没有更新或删除接口。它只能绑定本机回环地址；评审 AI 在另一台机器上时，需要通过受控的隧道或反向代理访问，不能直接把 API 暴露到公网。

访问令牌是本次服务的调用凭据，不是用户系统或持久账号；不要写入仓库或提交信息。API 能限制调用能力，但不能阻止仍然拥有项目目录访问权限的 AI 直接读文件，真正的源码隔离要靠把评审 AI 放在只能访问该 API 的环境中。

这个 API 也不改变历史评审，不强制用户只通过 API 提交；命令行 `review add` 仍然存在。要把它作为真正的评审入口，需要运行环境只把 API 地址和令牌交给评审 AI，并限制开发 AI 不能代评审。

### 合并前检查

```sh
dieci verify --base github/master
dieci verify --base github/master --json
```

命令比较 `base...HEAD` 的 Git 改动，要求：

1. 改动的代码行被当前新的代码片段覆盖；
2. 受影响的代码逻辑有当前可用的代码片段；
3. 受影响的代码逻辑有有效且可接受的语义评审。

这里的受影响逻辑包括：

- 关联的当前片段覆盖了改动行；
- 描述内容相对基线发生变化或新增；
- 关联片段集合或内容哈希变化；
- 关联的基线片段覆盖了被删除的代码行。

评审是否通过：

- `consistent` 可以通过；
- `partial` 当 `allowPartialReview` 为 `true` 时可以通过；
- `contradictory`、`insufficient` 和已过期评审不能通过。

`verify` 不写数据，不保存 Git commit。退出码：`0` 通过，`1` 有违规或运行错误，`2` 参数错误。当前目录必须是 Git 仓库根目录。

#### 检查条件配置

默认读取 `.dieci/verify.json`，不存在时用默认值：

```json
{
  "schemaVersion": 1,
  "exclude": [".dieci/", ".github/", "vendor/", "node_modules/", "*.md", ".gitignore", "go.mod", "go.sum", "LICENSE"],
  "requireReview": true,
  "allowPartialReview": true
}
```

- `exclude`：跳过文档、配置和非源码目录。
- `requireReview`：关闭后不检查语义评审。
- `allowPartialReview`：关闭后只接受 `consistent`。
- 当前检查条件是固定规则，配置只负责开关和范围；以后可以继续增加。

在 GitHub 上，`.github/workflows/verify.yml` 会在 Pull Request 上执行测试、`go vet`、构建和 `dieci verify`。其中合并前检查使用基线提交构建的 dieci 和基线提交中的检查条件，避免通过 Pull Request 修改校验程序或检查条件。

本仓库的 `master` 已配置 GitHub 合并限制：必须通过 Pull Request；必须让 `dieci merge check` 成功；合并前分支必须与最新的 `master` 保持一致；禁止强制推送和删除分支；管理员也不能绕过。这个限制不要求人工批准，语义评审仍由 AI 提交（通过 CLI 或评审 API）。Fork 或把仓库复制到别处时，需要在对应的 GitHub 仓库中重新配置这些限制。

### 只读界面

```sh
dieci ui
dieci ui --addr 127.0.0.1:5000
```

默认地址 `http://127.0.0.1:4173`，只允许监听本机回环地址。

页面显示：

- 代码逻辑列表，可按标题、正文、代码原文、文件路径等搜索；
- 每条代码逻辑的创建、更新时间；
- 每个关联代码片段的真实原文、路径、行号、语言、关系、内容指纹和采集时间；
- 每个片段的漂移状态：快照匹配、代码已变化、已移动、文件缺失、无法读取；
- 语义评审：最近结论、评审人和时间、逐条断言、代码证据、遗漏行为和待复核原因；
- “业务注释”视图：可搜索的业务注释列表，显示注释文本、关联代码逻辑和实现字符占比；详情显示注释全文、关联代码逻辑的标题和描述，以及该注释的字符统计；
- 实现字符占比：覆盖字符只来自该注释关联代码逻辑中当前仍为 `fresh` 且关系为 `implements` 的代码片段，只看这些片段在当前文件对应行范围内的非空白 Unicode 字符；同一注释的多个片段或重叠区间按“文件 + 行 + 字符位置”并集去重。分母是工作区文本文件按 `.dieci/verify.json` 的 `exclude` 规则排除后的非空白 Unicode 字符总数，遍历时跳过 `.git`、二进制文件和非法 UTF-8；不依赖 Git，且不随选中的注释变化。页面同时显示百分比（保留 1 位小数）和原始字符数；
- 公共字符是被多条业务注释覆盖的非空白字符（按注释覆盖集合判定，不按代码逻辑数量）。对当前选中的注释，“去除公共代码”开关（默认关闭）只切换该注释自己的展示口径：包含公共（该注释覆盖的全部字符）或去除公共（仅被该注释覆盖的字符）；详情始终同时显示包含公共的字符数/百分比、去除公共的字符数/百分比和公共字符数。其他注释继续显示包含公共的百分比；
- 这些字符统计每次请求/刷新时按当前文件实时计算，不写入 `.dieci`；页面保持只读，不新增 AI/HTTP 写入接口。`.dieci/comments.json` 不存在时，注释区域显示友好的空态，不报错；
- 顶部统计：代码逻辑、代码片段、业务注释、过期片段、已评审、待复核、未评审；
- “关系图”两列视图：代码逻辑 → 代码片段，代码片段节点标出漂移状态。

页面只读，不提供编辑、采集、评审提交、审批或删除。页面内容来自 `.dieci` 数据；没有模型调用，也不会修改代码。

## 数据文件

当前版本的存储格式与旧版本不兼容，旧数据不会自动迁移。

### `.dieci/comments.json`

注释库，当前 `schemaVersion` 为 1。

```json
{
  "schemaVersion": 1,
  "comments": [
    {
      "id": "cmt-0123456789ab",
      "logicId": "ann-9e5025074d92",
      "text": "金额不可为零或负数。",
      "createdAt": "2026-12-30T10:02:00Z",
      "updatedAt": "2026-12-30T10:02:00Z"
    }
  ]
}
```

每个 `logicId` 必须指向已存在的 `kind=logic` 描述。`text` 允许为空，最多 20000 个 Unicode 字符。注释内容哈希为 `sha256("comment-v1\0" + id + "\0" + text)`，向上评审绑定这个哈希。

### `.dieci/annotations.json`

代码逻辑库，当前 `schemaVersion` 为 3。

```json
{
  "schemaVersion": 3,
  "annotations": [
    {
      "id": "ann-9e5025074d92",
      "kind": "logic",
      "title": "校验订单金额",
      "statement": "读取金额；金额大于零时返回 true，否则返回 false。",
      "status": "active",
      "createdAt": "2026-12-30T10:00:00Z",
      "updatedAt": "2026-12-30T10:00:00Z"
    }
  ]
}
```

### `.dieci/snippets.json`

代码片段库，当前 `schemaVersion` 为 2。

```json
{
  "schemaVersion": 2,
  "snippets": [
    {
      "id": "snip-123456789abc",
      "filePath": "src/order.go",
      "language": "go",
      "startLine": 3,
      "endLine": 5,
      "codeText": "func validate(amount int) bool {\n\treturn amount > 0\n}",
      "codeHash": "64位SHA-256",
      "capturedAt": "2026-12-30T10:01:00Z",
      "logics": [
        {
          "logicId": "ann-9e5025074d92",
          "relation": "implements",
          "createdAt": "2026-12-30T10:01:00Z"
        }
      ]
    }
  ]
}
```

`logics` 不能为空；每个 `logicId` 必须指向真实存在的 `kind=logic` 描述。

### `.dieci/reviews.json`

语义评审库，当前 `schemaVersion` 为 1，保存不可变评审记录。证据包含 `snippetId`、绝对行范围和从真实代码截取的 `quote`。读取和写入时会校验结构、目标和结论。

### `.dieci/up-reviews.json`

向上评审库，当前 `schemaVersion` 为 1，与 `.dieci/reviews.json` 分开存储。每条记录核对一条注释和一条代码逻辑描述。

```json
{
  "schemaVersion": 1,
  "reviews": [
    {
      "id": "urev-0123456789ab",
      "direction": "up",
      "logicId": "ann-9e5025074d92",
      "logicHash": "64位SHA-256",
      "commentId": "cmt-0123456789ab",
      "commentHash": "64位SHA-256",
      "result": "consistent",
      "reviewer": { "type": "ai", "name": "external-reviewer" },
      "createdAt": "2026-12-30T10:03:00Z"
    }
  ]
}
```

`result` 只能是 `consistent`、`partial`、`contradictory`、`insufficient` 之一；记录不保存 claims 或证据。`logicHash` 复用现有代码逻辑内容哈希（`sha256("logic-v1\0" + id + "\0" + title + "\0" + statement)`）；`commentHash` 是注释内容哈希。写入前校验代码逻辑和注释引用，读取和写入时校验记录。

### `.dieci/verify.json`

合并前检查条件配置，详见“检查条件配置”。

## 可靠性

- 写入前校验字段、路径、行范围、文本编码、内容指纹、代码逻辑引用和评审证据。
- 代码逻辑库、代码片段库、注释库、向下评审库和向上评审库分别使用文件锁、临时文件、`fsync`、原子重命名，写入后重新解析复核。
- 并发测试覆盖代码逻辑 24 路、代码片段 8 路，无丢失或重复 ID。
- 损坏 JSON、未知字段、旧格式、非法路径、空片段、越界范围、二进制文件和错误证据都会报错，不覆盖原文件。
- 漂移检查、评审失效和合并前检查只读，不自动修改数据。
- 对同一目标的多次评审保留历史；内容变化后旧评审保留但标为无效。

## 当前没有做

- 注释之上的业务层级，以及超出“注释 ↔ 代码逻辑”和“代码逻辑 ↔ 代码”两层的自动检查；
- 向上评审接入 `verify` 或只读界面门禁（API 已存在，但尚未集成）；
- 自动调用模型进行评审；
- 用户账号、角色系统或独立身份认证；评审 API 只使用单次运行令牌；
- 网页端写入、提交评审、审批或删除；
- 删除代码逻辑或代码片段的命令；
- Git hook、Windows 服务或开机自启；
- AST/函数级自动分析；
- 自动修改代码。

更多使用边界、JSON 结构和禁止事项见 [AI_README.md](AI_README.md)。

## 目录结构

```text
cmd/dieci/main.go                    CLI 入口
internal/annotations/                代码逻辑模型、校验、存储、更新、列表显示
internal/snippets/                   代码片段采集、漂移检查、存储
internal/comments/                   注释模型、校验、存储
internal/reviews/                    语义评审模型、输入生成、存储、失效判断
internal/upreviews/                  向上评审模型、校验、存储
internal/reviewapi/                  评审与注释 HTTP API，只开放输入、注释和评审提交能力
internal/verify/                     合并前检查、Git diff 解析、检查条件
internal/cli/                        命令解析与 JSON/文本输出
internal/webui/                      只读本地面板与数据 API
.github/workflows/verify.yml         GitHub Actions 自动检查
```

## 测试

```sh
go test ./...
go vet ./...
```

覆盖代码逻辑增加/修改、并发和损坏保护；代码片段真实采集、漂移和快照保留；语义评审结论、证据、失效和并发保护；注释创建、空文本、引用和内容哈希；向上评审结论、哈希绑定和存储隔离；评审 API 的令牌、四接口范围、输入输出和提交；合并前检查的覆盖、评审、删除行和配置；CLI JSON；只读页面数据；业务注释实现字符占比、全库分母、重叠去重和公共/独占统计。

## 许可证

MIT
