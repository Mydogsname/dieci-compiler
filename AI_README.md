# AI_README：给 AI 用户的操作约定

这份文件写给需要**操作 dieci-compiler** 的 AI 或自动化代理。它说明如何调用工具、如何读写评审、检查结果如何解释，以及哪些行为不能做。

> 如果你只是要理解或修改业务代码，请直接读最新源码、测试和项目规则。`.dieci` 和本文件都不是最新代码的替代品，也不是写代码时优先查阅的上下文库。

## 谁是用户

- **AI 开发用户**通过 CLI 和 JSON 写代码逻辑、采集代码片段、修改描述、检查漂移、运行合并前检查。
- **AI 评审用户**通过评审 API 获取某条代码逻辑的评审输入并提交评审；需要时也可以写注释和提交向上评审。也可以使用 `dieci review prompt` / `review add`，但隔离场景推荐给 API 地址和令牌。
- **人用户**通过本地只读页面查看：代码逻辑、代码片段、业务注释及其实现字符占比、漂移状态、语义评审和证据。页面不提供写入或审批操作。
- 本文档是 AI 入口的约定，不是人类 README 的复制品。

## 当前能力

```text
注释（按需现场写入）
    ↕ 向上评审（注释 ↔ 代码逻辑描述）
代码逻辑描述（kind=logic）
    ├── 代码片段（真实 codeText、路径、行号、SHA-256、采集时间）
    └── 语义评审（向下核对：描述 ↔ 当前代码片段）
```

- 通过 `review api` 写注释（`POST /api/comment`）和提交向上评审（`POST /api/review/up`）；目前没有对应的 CLI 子命令。
- `annotate add`：写代码逻辑描述。
- `annotate update`：修改描述，保留 ID 和创建时间；旧评审随之失效。
- `record`：采集当前工作区真实代码并关联代码逻辑。
- `check`：检查已保存代码片段是否仍匹配当前文件。
- `review prompt` / `review add` / `review list`：生成评审输入、提交评审、查看评审状态。
- `review api`：启动只开放评审输入、写注释、向下评审和向上评审的本地 HTTP API。
- `verify`：比较 Git 基线到当前 HEAD 的改动，执行合并前检查。
- `ui`：人看的只读展示页（含业务注释与实现字符占比）。

当前**没有**实现：注释之上的业务层级、向上评审接入 `verify`/UI 门禁、自动调用模型、删除接口、网页写入、Git hook、用户账号和角色系统。

## 先读：硬规则

1. **源码、测试和业务规则是依据。** 代码逻辑和代码片段只是某个时刻的记录。
2. **结构关联不等于语义一致。** `implements`、`supports`、`tests`、`references` 只表示已经建立关联。
3. **不要直接编辑 `.dieci` 下的 JSON。** 写入必须通过 CLI，保留校验、锁、原子写入和哈希核对。
4. **代码逻辑描述写可观察行为。** 写清条件、输入输出、状态变化、副作用、异常和边界；不写业务动机，也不复述语法。
5. **代码片段必须来自当前文件的实际行范围。** 使用 1 开始的行号，含首尾。
6. **代码改了就重新采集。** 旧片段保留为历史；`record` 不会自动更新它们。
7. **每个代码片段至少关联一条代码逻辑。**
8. **语义评审只能使用当前仍然新鲜的关联片段作为目标。** 已过期片段是历史，不是当前代码证据。
9. **内容或代码变化后旧评审自动失效。** 不要把旧评审继续当成当前结论。
10. **不要处理 Git commit 作为关系数据。** `verify` 只用 Git diff 取改动范围，不在 `.dieci` 中保存 commit。
11. **人侧页面只读。** 不要通过网页或 HTML 反推接口；AI 使用 `--json` 和专用命令。
12. **不要声称未实现的能力。**
13. **不要绕过 GitHub 合并限制。** 修改通过 Pull Request 提交，等待 `dieci merge check` 成功后再合并；不要直接推送或强制推送 `master`。
14. **评审 AI 的边界是评审 API 或 `review prompt`。** 不要把完整源码目录和已有评审交给评审 AI；评审 API 令牌只交给负责评审的 AI。
15. **评审 API 只读评审输入、写注释和评审记录。** 不要把它当成代码或代码逻辑写入接口；它没有代码逻辑、代码片段或历史评审接口。

## 标准流程

### 新增或修改代码

1. 直接读真实文件，修改代码。
2. 写或更新代码逻辑描述（`annotate add` / `annotate update`）。
3. 用 `record` 采集改动后的真实代码行范围。
4. 用 `check --json` 看哪些片段已过期。
5. 用 `review prompt` 生成评审输入，或启动评审 API，把 API 地址、令牌和代码逻辑 ID 交给独立评审 AI；开发 AI 不提交评审。
6. 用 `verify --base <基线> --json` 做合并前检查。
7. 通过 Pull Request 提交，等待 `dieci merge check` 成功；不要直接推送到 `master`。

注释和向上评审是可选的：需要时由评审 AI 或调用方通过评审 API 的 `/api/comment` 和 `/api/review/up` 现场写入；它们目前不参与 `verify`，dieci 也不强制任何 AI 调用或适配。

### 只改描述

1. `annotate update` 更新标题或正文。
2. 旧评审自动显示为待复核。
3. 重新跑评审，再提交新的评审记录。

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
  --body "读取金额；小于等于零时返回 false，否则返回 true。" \
  --json
```

- `--kind` 可省略，当前只支持 `logic`。
- 没有父子层级，`--parent` 不接受。
- `--title` 最多 160 字符，`--body` 最多 20000 字符。
- 可从 stdin 读取：

```sh
echo '{"title":"校验订单金额","statement":"读取金额；小于等于零时返回 false，否则返回 true。"}' |
  dieci annotate add --from-json --json
```

成功返回中的 `logic` 对象是刚创建的代码逻辑。

### 修改代码逻辑

```sh
dieci annotate update --id ann-9e5025074d92 \
  --title "校验订单金额" \
  --body "读取金额；金额大于零时返回 true，否则返回 false。" \
  --json
```

```sh
echo '{"id":"ann-9e5025074d92","title":"新标题","statement":"新描述"}' |
  dieci annotate update --from-json --json
```

- 保留 ID、类型、状态和创建时间；更新时间会改变。
- 描述内容哈希会改变，旧评审自动失效。
- ID 不存在、标题或正文为空、旧类型都会被拒绝。

### 采集代码片段

```sh
dieci record \
  --logic ann-9e5025074d92 \
  --file src/order.go \
  --start 18 \
  --end 24 \
  --relation implements \
  --json
```

- `--logic` 必须是真实存在、`kind=logic` 且状态为 `active` 的代码逻辑；可重复。
- `--file` 必须是工作区相对路径；拒绝绝对路径、`..`、`.dieci` 内部路径。
- `--start`、`--end` 从 1 开始，含首尾。
- 文件必须存在、是普通文件、可作为 UTF-8 文本读取；空片段和越界行范围被拒绝。
- 关系：`implements`（缺省）、`supports`、`tests`、`references`。
- 相同文件、行范围和代码哈希会复用旧片段并补充新的代码逻辑关系；重复关系幂等跳过。
- 代码变化后即使行范围不变也生成新片段，旧片段保留。

关键返回字段：

```json
{
  "ok": true,
  "snippet": {
    "id": "snip-...",
    "filePath": "src/order.go",
    "language": "go",
    "startLine": 18,
    "endLine": 24,
    "codeText": "...",
    "codeHash": "...",
    "capturedAt": "...",
    "logics": [
      { "logicId": "ann-...", "relation": "implements", "createdAt": "..." }
    ]
  },
  "created": true,
  "addedLogics": [ ... ],
  "skipped": 0
}
```

### 读取代码逻辑

```sh
dieci annotate list
dieci annotate list --json
```

`--json` 输出包含 `schemaVersion`、`annotations`、`snippets`。AI 应优先使用 `--json`。

### 检查代码是否漂移

```sh
dieci check --json
```

状态：

- `fresh`：当前文件对应位置仍等于保存的代码；
- `changed`：内容变了；
- `moved`：同样内容出现在其他行；
- `missing`：文件不存在；
- `unreadable`：文件不是普通文件、无法读取或不是 UTF-8 文本。

`check` 只读，不修改数据。全部 `fresh` 时退出码为 `0`；存在任何非 `fresh` 时退出码为 `1`。

### 评审输入

```sh
dieci review prompt --logic ann-9e5025074d92
```

命令**总是输出 JSON**，成功时结构为：

```json
{
  "ok": true,
  "prompt": {
    "direction": "down",
    "logic": { "id": "ann-...", "title": "...", "statement": "...", "logicHash": "..." },
    "snippets": [
      {
        "snippetId": "snip-...",
        "filePath": "src/order.go",
        "language": "go",
        "startLine": 18,
        "endLine": 24,
        "codeText": "...",
        "codeHash": "...",
        "relation": "implements"
      }
    ],
    "instructions": [ ... ]
  }
}
```

评审目标只包含该代码逻辑当前仍然新鲜的关联片段。没有当前可用片段时，命令失败。

### 提交语义评审

```sh
dieci review add --from-json --json
```

stdin 是一个评审 JSON。最小结构：

```json
{
  "direction": "down",
  "logicId": "ann-...",
  "logicHash": "来自 prompt.logic.logicHash",
  "targets": [
    { "snippetId": "snip-...", "codeHash": "来自 prompt.snippets 的 codeHash" }
  ],
  "reviewer": { "type": "ai", "name": "当前代理名称" },
  "claims": [
    {
      "text": "金额大于零时返回 true。",
      "status": "supported",
      "evidence": [
        { "snippetId": "snip-...", "startLine": 18, "endLine": 20 }
      ]
    }
  ],
  "missingBehaviors": [],
  "summary": "可选总结"
}
```

规则：

- `targets` 必须恰好覆盖该代码逻辑当前所有新鲜关联片段；缺少或多了都拒绝。
- `logicHash` 必须等于当前描述的内容哈希；描述变化后需重新获取 prompt。
- `reviewer.type` 只能是 `ai` 或 `human`；`reviewer.name` 不能为空。
- `claims` 至少一条，每条有 `text` 和 `status`。`status`：`supported`、`contradicted`、`insufficient`。
- `supported`、`contradicted` 必须有至少一条证据；`insufficient` 可以没有证据。
- 证据行号是**源文件的绝对行号**，必须落在目标片段的范围内。
- 不需要提交 `quote`；`dieci` 会从真实代码片段截取并存入评审。
- `missingBehaviors` 是“代码里有、描述里没写的重要行为”，每项必须有证据。
- `verdict` 可省略，工具会计算；如果填写，必须与计算结果一致。

结论计算：

```text
任意断言 contradictory                  → contradictory
否则任意断言 insufficient              → insufficient
否则 missingBehaviors 非空               → partial
否则 claims 为空                          → insufficient
否则                                      → consistent
```

成功返回：

```json
{
  "ok": true,
  "review": { "...": "完整评审记录" },
  "path": ".dieci/reviews.json"
}
```

### 查看语义评审

```sh
dieci review list
dieci review list --logic ann-9e5025074d92 --json
```

每条评审附带：

- `valid`：基于当前描述、目标片段和当前文件内容是否仍有效；
- `reasons`：无效原因，例如“代码逻辑描述已变化”“目标代码片段已过期”；
- `verdict`、`claims`、`evidence`、`reviewer`、`createdAt`。

历史评审不删除；内容或代码变化后旧记录保留但 `valid` 为 `false`。AI 在判断当前一致性时只能使用有效的最新评审。

### 评审 API

开发 AI 在项目根目录启动评审 API：

```sh
dieci review api --addr 127.0.0.1:4175 --reviewer-name external-reviewer
```

省略 `--addr` 时默认 `127.0.0.1:4175`。启动输出里会包含访问令牌。`--token <令牌>` 可以固定本次运行的令牌；不提供时每次启动都会生成随机令牌。API 只绑定本机回环地址，不支持直接监听公网地址。

接口有四个，都需要：

```text
Authorization: Bearer <token>
```

1. 获取评审输入：

```text
GET /api/review/prompt?logic=<代码逻辑ID>
```

```sh
curl -H "Authorization: Bearer <token>" \
  "http://127.0.0.1:4175/api/review/prompt?logic=ann-..."
```

返回：

```json
{
  "ok": true,
  "prompt": {
    "direction": "down",
    "logic": { "id": "ann-...", "title": "...", "statement": "...", "logicHash": "..." },
    "snippets": [ { "snippetId": "snip-...", "codeText": "...", "...": "..." } ],
    "instructions": [ "..." ]
  }
}
```

2. 提交评审：

```text
POST /api/review
Content-Type: application/json
```

请求体就是 `review add` 使用的评审 JSON。不要填写 `reviewer`；API 会使用启动时指定的 `--reviewer-name`，类型固定为 `ai`。如果请求里带了 `reviewer`，会被服务端覆盖。

成功返回：

```json
{
  "ok": true,
  "review": { "...": "完整评审记录" },
  "path": ".dieci/reviews.json"
}
```

3. 写注释：

```text
POST /api/comment
Content-Type: application/json
```

```sh
curl -X POST \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  --data-binary '{"logicId":"ann-...","text":"..."}' \
  http://127.0.0.1:4175/api/comment
```

请求体只有 `logicId` 和 `text`；`logicId` 必须是存在、`kind=logic` 且 active 的代码逻辑，`text` 允许为空，最多 20000 个 Unicode 字符。成功返回：

```json
{
  "ok": true,
  "comment": { "id": "cmt-...", "logicId": "ann-...", "text": "...", "createdAt": "...", "updatedAt": "..." }
}
```

4. 提交向上评审：

```text
POST /api/review/up
Content-Type: application/json
```

```sh
curl -X POST \
  -H "Authorization: Bearer <token>" \
  -H "Content-Type: application/json" \
  --data-binary '{"logicId":"ann-...","commentId":"cmt-...","result":"consistent"}' \
  http://127.0.0.1:4175/api/review/up
```

请求体只有 `logicId`、`commentId`、`result`。`commentId` 必须存在且属于该 `logicId`；`result` 只能是 `consistent`、`partial`、`contradictory`、`insufficient`。`logicHash`/`commentHash` 由服务端计算，`reviewer` 固定为启动时指定的 AI 名称（请求里带 `reviewer` 会按未知字段拒绝）。成功返回：

```json
{
  "ok": true,
  "review": { "id": "urev-...", "direction": "up", "...": "..." },
  "path": ".dieci/up-reviews.json"
}
```

注释可以由 AI 或调用方现场写入；向上评审只核对“注释 ↔ 代码逻辑描述”，向下评审核对“代码逻辑描述 ↔ 代码”。只有两种评审都通过，三层才一致。向上评审目前不参与 `verify`/UI 门禁，dieci 不强制任何 AI 行为；需要时自行调用和适配。

接口边界：

- 只提供“取某条代码逻辑的当前评审输入”“提交向下评审”“写注释”和“提交向上评审”；
- 不提供评审历史、评审列表、整文件源码读取、代码逻辑或代码片段写入、Git 操作；
- 注释写入 `.dieci/comments.json`，向下评审写入 `.dieci/reviews.json`，向上评审写入 `.dieci/up-reviews.json`；不需要数据库；
- 注释和评审记录都只能追加，没有更新或删除接口；
- 向上评审目前不参与 `verify` 或只读页面门禁；dieci 不强制调用，需要时由评审 AI 或调用方自行调用和适配；
- 令牌是本次服务的调用凭据，不是用户账号或持久身份；不要写进仓库、日志或提交信息；
- 令牌和 API 只能限制从接口访问的范围。若评审 AI 仍然拥有项目目录访问权限，它仍然可以直接读文件。真正的隔离要把评审 AI 放在只能访问 API 的环境中。
- API 不改变历史评审，也不强制所有评审都通过 API；命令行 `review add` 仍然存在。要把 API 当作唯一评审入口，需要运行环境只把 API 地址和令牌交给评审 AI，不把项目目录和 CLI 权限交给它。

### 合并前检查

```sh
dieci verify --base github/master --json
```

- `--base` 必填，可以是提交 SHA、分支或标签。
- 命令比较 `base...HEAD` 的 Git diff；当前目录必须是 Git 仓库根目录。
- Git 只用于取改动范围，不会写进 `.dieci` 数据。
- 不自动修改任何数据。

当前检查条件：

1. 改动过的代码行（新增或修改的行）有没有被当前新的代码片段覆盖；
2. 受影响逻辑有没有当前可用的代码片段；
3. 受影响逻辑有没有有效且可接受的语义评审。

“受影响逻辑”包括：

- 关联的当前片段覆盖了改动行；
- 描述内容相对基线发生变化或新增；
- 代码逻辑关联的片段集合/哈希相对基线发生变化；
- 关联的基线片段覆盖了被删除的代码行。

评审可接受性：

- `consistent` 始终可接受；
- `partial` 由配置 `allowPartialReview` 决定，默认允许；
- `contradictory`、`insufficient` 和已过期的评审不接受。

配置默认读取 `.dieci/verify.json`，不存在时使用默认值。可以用 `--config <路径>` 指定。CI 会从基线提交构建校验程序并读取该配置，避免通过 PR 修改检查逻辑或检查条件。

退出码：

- `0`：检查通过；
- `1`：有违规或运行错误；
- `2`：参数用法错误。

## 数据文件

### `.dieci/comments.json`

- `schemaVersion` 当前为 `1`；
- 字段：`id`、`logicId`、`text`、`createdAt`、`updatedAt`；
- `logicId` 必须指向已存在且 `kind=logic` 的代码逻辑；
- `text` 允许空字符串，最多 20000 个 Unicode 字符；
- 内容哈希：`sha256("comment-v1\0" + id + "\0" + text)`。

### `.dieci/annotations.json`

- `schemaVersion` 当前为 `3`；
- `kind` 只能是 `logic`；
- 字段：`id`、`kind`、`title`、`statement`、`status`、`createdAt`、`updatedAt`；
- 不接受 `parentId` 和旧业务类型。

### `.dieci/snippets.json`

- `schemaVersion` 当前为 `2`；
- 字段：`id`、`filePath`、`language`、`startLine`、`endLine`、`codeText`、`codeHash`、`capturedAt`、`logics`；
- 每个片段的 `logics` 非空；
- `codeHash` 是 `codeText` 的 SHA-256。

### `.dieci/reviews.json`

- `schemaVersion` 当前为 `1`；
- 保存不可变评审，包括 `logicId`、`logicHash`、`targets`、`reviewer`、`claims`、`missingBehaviors`、`verdict`、`createdAt`；
- 证据带 `snippetId`、源文件绝对行范围以及与代码原文一致的 `quote`；
- 旧评审靠内容哈希和当前目标重新判断失效，不删除历史。

### `.dieci/up-reviews.json`

- `schemaVersion` 当前为 `1`，与 `.dieci/reviews.json` 分开存储；
- 字段：`id`、`direction`（固定为 `up`）、`logicId`、`logicHash`、`commentId`、`commentHash`、`result`、`reviewer`、`createdAt`；
- `result` 只能是 `consistent`、`partial`、`contradictory`、`insufficient`；
- `reviewer` 固定为 `{type:"ai", name:...}`；不保存 claims 或证据；
- 写入前校验代码逻辑和注释引用；`logicHash` 复用代码逻辑内容哈希，`commentHash` 使用注释内容哈希。

### `.dieci/verify.json`

```json
{
  "schemaVersion": 1,
  "exclude": [".dieci/", ".github/", "*.md"],
  "requireReview": true,
  "allowPartialReview": true
}
```

- `exclude` 按路径或通配符跳过不属于源码的文件。
- `requireReview` 关闭后，合并前检查不检查语义评审。
- `allowPartialReview` 打开时，`partial` 评审可以通过；关闭后只接受 `consistent`。
- 当前没有任意自定义脚本条件；检查条件是固定规则，配置只能开关现有条件。

旧版数据不会自动迁移。发现旧格式时报告错误，不要自行删除或重写数据。

## 禁止事项

- 不要直接用脚本修改 `.dieci/*.json`。
- 不要把旧代码片段当作当前代码证据。
- 不要把“已关联”写成“语义一致”或“已验证”。
- 不要虚构代码片段、行范围、哈希、时间或评审证据。
- 不要在未获授权时修改业务代码。
- 不要把只读页面当作写入接口。
- 不要把评审 API 令牌写进仓库、日志或提交信息；不要把 API 直接暴露到公网。
- 不要用 `--no-verify` 或修改检查配置来绕过合并前检查；如果条件确实有误，按流程修改并评审。
- 不要把 `dieci verify` 的结果解释为证明了业务规则正确；它只证明当前数据满足已配置的检查条件。

## 错误和汇报

- 非零退出码必须读取错误并报告。
- 工具错误不要通过重建 JSON 或忽略校验来掩盖。
- 完成操作后至少报告：逻辑 ID、片段 ID、文件路径、行范围、关系、评审 ID 和结论、检查是否通过及剩余违规。
- 没有做的检查要明确说没做，例如“本次未写注释或未做向上评审，未核对注释 ↔ 代码语义”。

## 当前没有做

- 注释之上的业务层级；
- 向上评审接入 `verify` 或只读页面门禁（API 已存在，但尚未集成）；
- 自动调用模型进行评审；
- 用户账号、角色系统、持久身份认证和远程评审 API 暴露；
- 页面上的编辑、采集、评审提交或审批；
- 删除接口；
- Git hook、常驻 Windows 服务；
- 任何绕过人工确认或合并前检查的机制。

这些能力实现后，本文件需要同步更新。
