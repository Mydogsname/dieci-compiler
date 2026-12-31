# dieci-compiler

**English** | [简体中文](README.zh-CN.md)

Keep code and its stated intent in sync.

dieci records **code logic** descriptions, captures real **code snippets** as evidence, and has an independent AI reviewer submit item-by-item, **evidence-backed review** conclusions. When configured, `dieci verify` is a **merge gate**: before merging, it checks — according to the project configuration — that affected code logic has fresh snippet evidence and an acceptable semantic review. The workflow targets **semantic drift** between a description and the code, and is this project's **AI code review** process.

dieci does not detect AI-generated code, and it does not decide by itself whether a description matches its code: the review conclusions come from an independent reviewer, and `dieci verify` — when configured — applies them together with the configured check conditions. dieci never calls a model automatically, and the local page is read-only.

## 30-second Quick Start

```sh
dieci init
dieci annotate add --title "Validate order amount" --body "Reads the amount; returns true when it is greater than zero, otherwise false." --json
dieci record --logic ann-... --file src/order.go --start 3 --end 5 --relation implements --json
dieci check --json
dieci review prompt --logic ann-...
```

Here is what `dieci check --json` prints after the record above (a real run, abridged):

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

## Two user entry points

| User | How to use | What they can do |
|---|---|---|
| AI user | `dieci` CLI, `dieci review api`, `--json`, [AI_README.md](AI_README.md) (AI operator guide, currently in Chinese) | Write comments, write and edit code logic, capture code snippets, check drift, submit downward and upward reviews, run the pre-merge check |
| Human user | Local read-only page `dieci ui`, this README | Browse code logic, code text, business comments with implementation character share, relations, drift, review conclusions and evidence |

The human-facing page is currently **display only**: it offers no editing, capture, review submission or approval. Code logic and code snippet writes go through the CLI; comments and upward reviews can also be written through the review API. The project configuration decides which check conditions apply and which review conclusions are acceptable.

## Current model

```text
Comment (business comment, written on demand)
    ↕ upward review (comment ↔ code logic description)
Code logic description (kind=logic)
    ├── Code snippet (real code text, path, start/end lines, SHA-256, capture time)
    └── Semantic review (code logic description ↔ current code snippets, checked downward)
```

- Comments are added on demand through the review API and stored in `.dieci/comments.json`; upward reviews are stored separately in `.dieci/up-reviews.json`.
- The three layers are consistent only when the upward review (comment ↔ code logic description) and the downward review (code logic description ↔ code) both pass. Upward reviews do not participate in `verify` or the read-only UI yet.
- `verify` currently checks code snippet freshness and downward semantic reviews only.
- Git commits are not treated as annotation relation data.
- `record` does not read Git; `verify` uses Git diff only to obtain the change scope for the current comparison.
- dieci does not call a model automatically.
- A relation only means "an association has been established"; it does not automatically mean "semantically consistent".

## Build

Go 1.24+ is required. Core writing and viewing do not need Git; `verify` and CI checks need Git.

```sh
go build -o dieci.exe ./cmd/dieci      # Windows
go build -o dieci ./cmd/dieci          # Linux / macOS
```

## Quick Start

```sh
dieci init

dieci annotate add \
  --title "Validate order amount" \
  --body "Reads the amount; returns true when it is greater than zero, otherwise false." \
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

## Commands

### Initialization

```sh
dieci init
```

Creates `.dieci/annotations.json`. Repeated runs keep existing content; a corrupted or old-format file is not overwritten.

### Write code logic

```sh
dieci annotate add \
  --title "Validate order amount" \
  --body "Reads the amount; returns true when it is greater than zero, otherwise false." \
  --json
```

- Only `kind=logic` is supported at the moment; `--kind` may be omitted.
- There is no parent/child hierarchy; `--parent` is not accepted.
- `--title` is at most 160 characters; `--body` is at most 20000 characters.
- JSON can be read from stdin:

```sh
echo '{"title":"Validate order amount","statement":"Reads the amount; returns true when it is greater than zero, otherwise false."}' |
  dieci annotate add --from-json --json
```

### Edit code logic

```sh
dieci annotate update \
  --id ann-9e5025074d92 \
  --title "Validate order amount" \
  --body "Returns false when the amount is less than or equal to zero, otherwise true." \
  --json
```

Or:

```sh
echo '{"id":"ann-9e5025074d92","title":"New title","statement":"New description"}' |
  dieci annotate update --from-json --json
```

- The ID, kind, status and creation time are kept; the update time changes.
- Old semantic reviews become invalid automatically after the description changes.
- An empty title or body, or a nonexistent ID, is rejected.

### View code logic

```sh
dieci annotate list
dieci annotate list --json
```

`dieci annotate list` prints the creation time, the full description and the locations of linked code snippets. `--json` outputs `schemaVersion`, `annotations` and `snippets` (abridged):

```json
{
  "schemaVersion": 3,
  "annotations": [
    {
      "id": "ann-9e5025074d92",
      "kind": "logic",
      "title": "Validate order amount",
      "statement": "Reads the amount; returns true when it is greater than zero, otherwise false.",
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

### Capture code snippets

```sh
dieci record \
  --logic ann-efcf1a9f6f8d \
  --file src/order.go \
  --start 18 \
  --end 24 \
  --relation implements \
  --json
```

- `--logic`: the ID of an active (`status=active`) `kind=logic` code logic; repeatable.
- `--file`: a workspace-relative path; absolute paths, `..` and paths inside `.dieci` are rejected.
- `--start`, `--end`: 1-based and inclusive.
- `--relation`: `implements` (default) / `supports` / `tests` / `references`.
- The file must exist, be a regular file, and be readable as UTF-8 text; binary files, empty snippets and out-of-range selections are rejected.
- The same file, line range and code hash reuse the old snippet and add new logic relations; duplicate relations are skipped.
- If the code content changes, a new snippet is created even when the line range is the same; old snippets and code text are kept.
- Old snippets are currently not updated automatically; capture them again after the code changes.

### Check whether code has drifted

```sh
dieci check
dieci check --json
```

Read-only check of whether the current workspace still matches saved snippets; it modifies no files.

Statuses:

- `fresh`: the corresponding location in the current file still equals the saved code;
- `changed`: the content has changed;
- `moved`: the same content appears at other lines;
- `missing`: the file does not exist;
- `unreadable`: not a regular file, a read failure, or not UTF-8 text.

The exit code is `0` when everything is fine, and `1` when any snippet is not `fresh`. Stale snippets count only as history during the check and are no longer current code targets; to become current evidence again they must be captured again first.

### Semantic review

A review asks whether the code logic description actually captures the real code, not merely whether an association exists.

#### Generate review input

```sh
dieci review prompt --logic ann-efcf1a9f6f8d
```

Always outputs JSON. It contains:

- the title, description and content hash of the code logic;
- the currently fresh linked code snippets (id, path, line range, code text, hash, relation);
- review instructions.

If the code logic has no currently available snippets, the command fails and asks you to capture them again first.

#### Submit a review

```sh
dieci review add --from-json --json
```

Reads review JSON from stdin. The AI fills it in based on the prompt output and the real code:

- `claims`: individual behavioral assertions broken out of the description;
- the status of each assertion: `supported` / `contradicted` / `insufficient`;
- code evidence: `snippetId` and absolute start/end lines in the source file;
- `missingBehaviors`: important behaviors present in the code but not stated in the description;
- `reviewer`: `ai` or `human`, plus a name;
- an optional `summary`.

Constraints:

- `targets` must cover all currently fresh linked snippets;
- `logicHash` must match the current description; after the description changes, fetch the prompt again;
- `supported` and `contradicted` must have evidence; every `missingBehaviors` entry must have evidence;
- evidence line numbers must fall within the target snippet ranges; `quote` is extracted automatically by the tool from the real code;
- the tool computes the verdict from the claims and omissions; if a `verdict` is supplied when submitting, it must match the computed result.

Verdicts:

| Verdict | Meaning |
|---|---|
| `consistent` | Every assertion has evidence, there are no important omissions, and there are no contradictions |
| `partial` | The written assertions have evidence, but important behaviors in the code are not described |
| `contradictory` | At least one assertion contradicts the code |
| `insufficient` | Evidence for some assertion is insufficient to decide |

#### View reviews

```sh
dieci review list
dieci review list --logic ann-efcf1a9f6f8d --json
```

Each review includes:

- whether it is still valid (`valid`) and the reasons (`reasons`);
- the reviewer, time, targets and verdict;
- the evidence, quoted code and missing behaviors for every assertion.

Old reviews are not deleted. After the code logic description, the set of linked snippets or the code snapshots change, old reviews show `valid: false` and must be reviewed again.

### Review API

Provides the reviewing AI with a local HTTP API for the review loop: read review input, write a comment, submit a downward review and submit an upward review. It does not provide user accounts or role registration, nor any write endpoint for code, code logic or code snippets.

```sh
dieci review api --addr 127.0.0.1:4175 --reviewer-name external-reviewer
```

When `--addr` is omitted, the default is `127.0.0.1:4175`. The access token is printed at startup; `--token <token>` can fix the token for the current run. When `--reviewer-name` is omitted, `review-api` is used. The API binds only to a loopback address; a non-loopback listen address is rejected. The API reads project data from the current workspace; comments are written to the current project's `.dieci/comments.json`, downward reviews to `.dieci/reviews.json` and upward reviews to `.dieci/up-reviews.json`, with no database.

There are four endpoints, and all require this request header:

```text
Authorization: Bearer <token>
```

1. Fetch the review input for a code logic entry:

   ```sh
   curl -H "Authorization: Bearer <token>" \
     "http://127.0.0.1:4175/api/review/prompt?logic=ann-..."
   ```

   Returns the same JSON input package as `dieci review prompt`, containing only that code logic's description and its currently fresh linked snippets.

2. Submit a review:

   ```sh
   curl -X POST \
     -H "Authorization: Bearer <token>" \
     -H "Content-Type: application/json" \
     --data-binary @review.json \
     http://127.0.0.1:4175/api/review
   ```

   The request body is the review JSON used by `dieci review add`. `reviewer` does not need to be filled in: the API uses the reviewer name from `--reviewer-name` at startup and the type `ai`. A `reviewer` submitted in the request is overwritten by the API.

3. Write a comment:

   ```sh
   curl -X POST \
     -H "Authorization: Bearer <token>" \
     -H "Content-Type: application/json" \
     --data-binary '{"logicId":"ann-...","text":"..."}' \
     http://127.0.0.1:4175/api/comment
   ```

   The request body has only `logicId` and `text`. `logicId` must point to an existing, active `kind=logic` description; `text` may be empty and is limited to 20000 Unicode characters. The comment is stored in `.dieci/comments.json` and the response is `{"ok":true,"comment":{...}}`; use the returned `comment.id` (`cmt-...`) for the upward review.

4. Submit an upward review:

   ```sh
   curl -X POST \
     -H "Authorization: Bearer <token>" \
     -H "Content-Type: application/json" \
     --data-binary '{"logicId":"ann-...","commentId":"cmt-...","result":"consistent"}' \
     http://127.0.0.1:4175/api/review/up
   ```

   The request body has only these three fields. `commentId` must exist and belong to `logicId`; `result` is exactly one of `consistent`, `partial`, `contradictory`, `insufficient`. The API computes `logicHash` and `commentHash`, forces `reviewer` to `{"type":"ai","name":"<reviewer-name>"}`, appends the record to `.dieci/up-reviews.json`, and returns `{"ok":true,"review":{...},"path":".dieci/up-reviews.json"}`.

Comments can be written on the spot by the AI or caller. An upward review only checks the comment ↔ code logic description; a downward review checks the code logic description ↔ code. The three layers are consistent only when both reviews pass. Upward reviews are not yet part of the `verify`/UI gate, and dieci does not force any AI behavior: use and adapt them as needed.

This API does not provide: review history, review listing, whole-file source reads, code logic writes, code snippet capture, Git operations or page endpoints. A reviewing AI holding the token can only read review input, write comments and submit downward or upward reviews through these four endpoints. Comment and review records are append-only; there is no update or delete endpoint. It can only bind to a loopback address; if the reviewing AI runs on another machine, access it through a controlled tunnel or reverse proxy, and never expose the API directly to the public internet.

The access token is a call credential for this service, not a user system or persistent account; do not write it into the repository or commit messages. The API can limit what can be called, but it cannot stop an AI that still has access to the project directory from reading files directly. Real source isolation depends on placing the reviewing AI in an environment that can only access this API.

This API does not change historical reviews, nor does it force users to submit only through the API; the command-line `review add` still exists. To make it the real review entry point, the runtime environment must give only the API address and token to the reviewing AI, and must prevent the developing AI from reviewing on the reviewer's behalf.

### Pre-merge check

```sh
dieci verify --base github/master
dieci verify --base github/master --json
```

The command compares the Git changes in `base...HEAD` and requires:

1. changed code lines are covered by current new code snippets;
2. affected code logic has currently available code snippets;
3. affected code logic has a valid and acceptable semantic review.

Affected logic here includes:

- an associated current snippet covers changed lines;
- the description content changed or was added relative to the baseline;
- the set of linked snippets or a content hash changed;
- an associated baseline snippet covers deleted code lines.

Whether a review passes:

- `consistent` passes;
- `partial` passes when `allowPartialReview` is `true`;
- `contradictory`, `insufficient` and stale reviews do not pass.

`verify` writes no data and saves no Git commit. Exit codes: `0` pass, `1` violations or a runtime error, `2` argument error. The current directory must be the root of the Git repository.

#### Check condition configuration

By default it reads `.dieci/verify.json`; when the file does not exist, the defaults apply:

```json
{
  "schemaVersion": 1,
  "exclude": [".dieci/", ".github/", "vendor/", "node_modules/", "*.md", ".gitignore", "go.mod", "go.sum", "LICENSE"],
  "requireReview": true,
  "allowPartialReview": true
}
```

- `exclude`: skip documentation, configuration and non-source directories.
- `requireReview`: when disabled, semantic reviews are not checked.
- `allowPartialReview`: when disabled, only `consistent` is accepted.
- The check conditions are currently fixed rules; the configuration only controls switches and scope, and more may be added later.

On GitHub, `.github/workflows/verify.yml` runs tests, `go vet`, the build and `dieci verify` on pull requests. The pre-merge check uses the dieci built from the base commit and the check conditions from the base commit, so a pull request cannot change the validator or the conditions.

This repository's `master` has GitHub merge restrictions configured: changes must go through a pull request; the `dieci merge check` status must succeed; the head branch must be up to date with the latest `master`; force pushes and branch deletion are disabled; administrators cannot bypass these restrictions. These restrictions do not require human approval; semantic reviews are still submitted by AI (through the CLI or the review API). Forking the repository or copying it elsewhere requires reconfiguring these restrictions in the corresponding GitHub repository.

### Read-only UI

```sh
dieci ui
dieci ui --addr 127.0.0.1:5000
```

The default address is `http://127.0.0.1:4173`; only loopback listen addresses are allowed.

The page displays:

- a list of code logic entries, searchable by title, description, code text, file path and more;
- the creation and update time of each code logic entry;
- the real code text, path, line numbers, language, relation, content fingerprint and capture time of each linked code snippet;
- the drift status of each snippet: snapshot matches, code changed, moved, file missing, unreadable;
- semantic reviews: latest verdict, reviewer and time, individual assertions, code evidence, missing behaviors and reasons for re-review;
- a "business comments" view: a searchable comment list showing each comment's text, linked code logic and implementation character share; the detail panel shows the comment text, linked code logic title and description, and the comment's character statistics;
- implementation character share: covered characters are the non-whitespace Unicode characters in the current file line ranges of the comment's linked code snippets that are currently `fresh` with relation `implements`; overlapping snippets and ranges of the same comment are deduplicated by file, line and character position. The denominator is the total number of non-whitespace Unicode characters in workspace text files after applying the `.dieci/verify.json` `exclude` rules, skipping `.git`, binary files and invalid UTF-8; it is computed from the working tree without Git and never changes with the selected comment. The page shows the percentage (one decimal place) together with the raw character count;
- common characters are non-whitespace characters covered by more than one business comment (judged by comment coverage sets, not by the number of code logic entries). For the currently selected comment, the "remove common code" switch (off by default) switches only that comment's displayed statistics between including common (all characters covered by the comment) and excluding common (characters covered only by that comment); the detail panel always shows the included count/percentage, the excluded count/percentage and the common character count. Other comments keep showing the included-common percentage;
- these character statistics are computed on every request/refresh from the current files and are not written to `.dieci`; the page stays read-only and adds no AI/HTTP write interface. When `.dieci/comments.json` does not exist, the comment area shows an empty state instead of an error;
- top statistics: code logic, code snippets, business comments, stale snippets, reviewed, needs re-review, unreviewed;
- a two-column "relations" view: code logic → code snippets, with drift status marked on snippet nodes.

The page is read-only: it offers no editing, capture, review submission, approval or deletion. Its content comes from `.dieci` data; there are no model calls and it does not modify code.

## Data files

The storage format of the current version is incompatible with older versions; old data is not migrated automatically.

### `.dieci/comments.json`

The comment store, currently at `schemaVersion` 1.

```json
{
  "schemaVersion": 1,
  "comments": [
    {
      "id": "cmt-0123456789ab",
      "logicId": "ann-9e5025074d92",
      "text": "The amount must not be zero or negative.",
      "createdAt": "2026-12-30T10:02:00Z",
      "updatedAt": "2026-12-30T10:02:00Z"
    }
  ]
}
```

Each `logicId` must point to an existing `kind=logic` description. `text` may be empty and is limited to 20000 Unicode characters. The comment content hash is `sha256("comment-v1\0" + id + "\0" + text)`; upward reviews bind this hash.

### `.dieci/annotations.json`

The code logic store, currently at `schemaVersion` 3.

```json
{
  "schemaVersion": 3,
  "annotations": [
    {
      "id": "ann-9e5025074d92",
      "kind": "logic",
      "title": "Validate order amount",
      "statement": "Reads the amount; returns true when it is greater than zero, otherwise false.",
      "status": "active",
      "createdAt": "2026-12-30T10:00:00Z",
      "updatedAt": "2026-12-30T10:00:00Z"
    }
  ]
}
```

### `.dieci/snippets.json`

The code snippet store, currently at `schemaVersion` 2.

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
      "codeHash": "64-char SHA-256",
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

`logics` must not be empty; each `logicId` must point to an existing `kind=logic` description.

### `.dieci/reviews.json`

The semantic review store, currently at `schemaVersion` 1, holding immutable review records. Evidence contains `snippetId`, absolute line ranges and a `quote` extracted from the real code. Structure, targets and verdicts are validated on read and write.

### `.dieci/up-reviews.json`

The upward review store, currently at `schemaVersion` 1, separate from `.dieci/reviews.json`. Each record checks a comment against the code logic description.

```json
{
  "schemaVersion": 1,
  "reviews": [
    {
      "id": "urev-0123456789ab",
      "direction": "up",
      "logicId": "ann-9e5025074d92",
      "logicHash": "64-char SHA-256",
      "commentId": "cmt-0123456789ab",
      "commentHash": "64-char SHA-256",
      "result": "consistent",
      "reviewer": { "type": "ai", "name": "external-reviewer" },
      "createdAt": "2026-12-30T10:03:00Z"
    }
  ]
}
```

`result` is exactly one of `consistent`, `partial`, `contradictory`, `insufficient`; records store no claims or evidence. `logicHash` reuses the existing logic content hash (`sha256("logic-v1\0" + id + "\0" + title + "\0" + statement)`); `commentHash` is the comment content hash. The logic and comment references are validated before writing, and records are validated on read and write.

### `.dieci/verify.json`

The pre-merge check condition configuration; see "Check condition configuration" above for details.

## Reliability

- Fields, paths, line ranges, text encoding, content fingerprints, code logic references and review evidence are validated before writing.
- The code logic store, snippet store, comment store, downward review store and upward review store each use file locks, temporary files, `fsync` and atomic renames, and re-parse and verify after writing.
- Concurrency tests cover 24 concurrent code logic writes and 8 concurrent snippet writes, with no lost or duplicated IDs.
- Corrupted JSON, unknown fields, old formats, illegal paths, empty snippets, out-of-range selections, binary files and invalid evidence all produce errors without overwriting the original files.
- Drift checks, review invalidation and the pre-merge check are read-only and do not modify data automatically.
- Multiple reviews for the same target keep their history; after content changes, old reviews are retained but marked invalid.

## Not implemented yet

- A business hierarchy above comments, and checks beyond the comment ↔ code logic and code logic ↔ code layers;
- upward reviews participating in `verify` or the read-only UI (the API exists, but these integrations do not yet);
- automatic model calls for review;
- user accounts, a role system or independent identity authentication; the review API uses only a per-run token;
- web-side writes, review submission, approval or deletion;
- commands to delete code logic or code snippets;
- Git hooks, Windows services or startup auto-run;
- AST/function-level automatic analysis;
- automatic code modification.

For more usage boundaries, JSON structures and prohibitions, see [AI_README.md](AI_README.md) (the AI operator guide is currently in Chinese).

## Directory structure

```text
cmd/dieci/main.go                    CLI entry point
internal/annotations/               Code logic model, validation, storage, updates, list rendering
internal/snippets/                  Code snippet capture, drift checks, storage
internal/comments/                  Comment model, validation, storage
internal/reviews/                   Semantic review model, prompt generation, storage, invalidation
internal/upreviews/                 Upward review model, validation, storage
internal/reviewapi/                 Review/comment HTTP API exposing prompt, comment and review submission only
internal/verify/                    Pre-merge check, Git diff parsing, check conditions
internal/cli/                       Command parsing and JSON/text output
internal/webui/                     Read-only local page and data API
.github/workflows/verify.yml        Automated GitHub Actions check
```

## Tests

```sh
go test ./...
go vet ./...
```

Covers code logic addition/editing, concurrency and corruption protection; real code snippet capture, drift and snapshot retention; semantic review verdicts, evidence, invalidation and concurrency protection; comment creation, empty text, references and content hashes; upward review results, hash binding and storage isolation; review API tokens, four-endpoint scope, input/output and submission; pre-merge check coverage, reviews, deleted lines and configuration; CLI JSON; read-only page data; business comment character-share counting, workspace denominator, overlap deduplication and common/exclusive statistics.

## License

MIT
