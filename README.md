# dieci-compiler（叠词）

把几份中文文档拆成「一句一行」，再按「词」把相关的句子配成对，最后只用这些配对出成品——成品里每个字都能追回到原文。

## 安装

从 GitHub 装：

```sh
pnpm dsh plugin --profile <profile> add github:Mydogsname/dieci-compiler
```

从本地目录装（改代码时）：

```sh
pnpm dsh plugin --profile <profile> add ./dieci-compiler
```

卸载：

```sh
pnpm dsh plugin --profile <profile> remove dieci-compiler
```

装完重启宿主，会话里就有五个工具、三条命令和一段系统提示。

本插件依赖 DSH 自带的 `@deepseek-ai/dsh-tools` 与 `@deepseek-ai/dsh-llm`，不自己带这两个包；实测于 `0.1.0-rc.5`。

## 五个工具

| 工具 | 作用 |
|---|---|
| `decompose` | 正文 → 语义文件（自检不过不落盘，重试 3 次） |
| `check_notes` | 只读对账：一句一行 / 保真 / 覆盖 / 组间空行 |
| `dieci` | 无题提取：多份语义 → 注释表 + 剩余文本 |
| `supplement` | 有题提取：剩余文本 + 题目 → 主题注释表 |
| `compose` | 注释表 + 剩余文本 → 提示词（语义的语言投影） |

三条命令只是把它们串起来。要指定注释表层次或落点，直接调工具。

```
        源文 ──decompose──> 语义文件 ──dieci──> 注释表 + 剩余文本
                                            │
                       剩余文本 ──supplement──> 主题注释表（补规格与约束）
                                            │
                        注释表 ──compose──> 提示词
```

**词怎么立**（dieci / supplement 口径）：词是实体或属性名词，用原文的叫法（单字名词、代词照原文，不改写）；一个词至少 1 条配对、每词最多 5 条；配对是「关于它的句子」；同一实体合并，不拆实体；一句只归一个词，按陈述对象判（承前省略按前文本体算）；每句要么归一个词，要么留在剩余文本，不为给句子找归属硬立词。

## 测试

```sh
npm test
```

- `test/text.mjs`：文本判据（切句、对账、取词、主题核对、捏造约束核对）
- `test/host-imports.mjs`：核对宿主导出是否真的存在
- `test/load.mjs`：用真宿主的 `defineTool` 把插件 apply 一遍，确认五个工具都注册上

后两个找不到宿主安装时跳过，不当失败。

## 许可

MIT
