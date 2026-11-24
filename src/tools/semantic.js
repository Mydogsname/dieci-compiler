import fs from 'node:fs/promises'
import path from 'node:path'
import { defineTool } from '@deepseek-ai/dsh-tools'
import { callModel } from '../core/llm.js'
import { ok, fail, TEXT_OUTPUT } from '../core/result.js'
import { checkNotes, parseSemantic, renderSemantic, semanticPathFor } from '../core/text.js'

/**
 * 语义文件的两件事：拆解（写）与对账（读）。
 *
 * 原来 decompose.js 与 check_notes.js 分开：前者把源文拆成语义文件并自检，
 * 后者只读地核对语义文件与源文是否一致。两者共用 core/text.js 的 checkNotes，
 * 逐字同源——合成一个 semantic.js，两个工具工厂都在这里。
 */

// ─── decompose ───

const DECOMPOSE_SYSTEM = `你是语义划分器。把正文按语义分组，只输出列表本身。

格式（逐条照做）：
1. 一句一行：正文在 。！？； 处断句，一句原样占一行。
2. 次序不变：行序 = 正文语序。不合句、不拆句、不重复、不遗漏。
3. 组间空一行：同一方面的相邻句归一组，组与组之间只空一行（不是两行）。
4. 一字不动：不改标点、不补字、不删字、不换词。
5. 只输出列表：不写前言、不写解释、不编号、不加标题、不包代码块。`

/** 重试次数上限（含首次） */
const MAX_ATTEMPTS = 3

// ─── 把自检结果写成人话，交回模型重做 ───
function feedbackFor(report) {
    const parts = []
    const line = items => items.slice(0, 6).map(l => `· ${l}`).join('\n')
    if (report.bad.length) parts.push(`这些行与正文对不上（改字/编造/次序不对）：\n${line(report.bad)}`)
    if (report.missing.length) parts.push(`这些源句没有出现：\n${line(report.missing)}`)
    if (report.problems.length) parts.push(`结构问题：\n${line(report.problems)}`)
    return parts.join('\n')
}

// ─── 工具工厂 ───
export function makeDecomposeTool({ ctx } = {}) {
    return defineTool({
        name: 'decompose',
        description: `划分语义：读文件正文，调模型做语义划分并自检，通过后落盘到 语义/<主名>-语义.txt。
【参数】
- file：被划分的源文件，绝对路径，必填。
【行为】
- 读文件正文。
- 调模型划分（当前会话的 provider/model，temperature 0，不思考）。
- 自检：一句一行、行序同源文、一字不改、组间恰好一个空行、每句都在且不重复。
- 不通过就不落盘，带问题清单重试（最多 3 次）；仍不通过则保留旧语义文件并报错。
- 通过后写 源文件同目录/语义/<主名>-语义.txt；源文件不动。`,
        parameters: {
            file: {
                type: 'string',
                required: true,
                description: '被划分的源文件，绝对路径',
            },
        },
        output: TEXT_OUTPUT,

        async execute(args, exec) {
            try {
                const file = String(args?.file ?? '').trim()
                if (!file) return fail('拆解失败：缺少 file 参数（被划分的源文件绝对路径）')
                if (!path.isAbsolute(file)) return fail(`拆解失败：file 必须是绝对路径（${file}）`)

                // ── 1. 读正文 ──
                const raw = await fs.readFile(file, 'utf-8').catch(() => null)
                if (raw === null) return fail(`拆解失败：文件读不了（${file}）`)
                const body = raw.replace(/^\uFEFF/u, '').trim()
                if (!body) return fail(`拆解失败：文件没有正文（${file}）`)

                // ── 2. 调模型 + 自检 + 重试 ──
                let report = null
                let noteText = ''
                let attempts = 0

                for (let attempt = 1; attempt <= MAX_ATTEMPTS; attempt++) {
                    attempts = attempt
                    const prompt = attempt === 1
                        ? body
                        : `${body}\n\n—— 上一轮输出不合格，问题如下 ——\n${feedbackFor(report)}\n请按格式重做，只输出列表。`

                    const r = await callModel(ctx, exec, DECOMPOSE_SYSTEM, prompt)
                    if (!r.ok) return fail(`拆解失败：${r.error}`)

                    const lines = parseSemantic(r.text)
                    if (!lines.some(Boolean)) {
                        report = { bad: [], missing: [], problems: ['模型没有输出语义单元'] }
                        continue
                    }

                    noteText = renderSemantic(lines)
                    report = checkNotes(body, noteText)
                    if (report.ok) break
                }

                // ── 3. 检查不过：不落盘，保留旧文件 ──
                if (!report?.ok) {
                    const detail = [
                        report?.bad.length ? `保真未过：\n` + report.bad.map(l => `  · ${l}`).join('\n') : '',
                        report?.missing.length ? `覆盖未过：\n` + report.missing.map(l => `  · ${l}`).join('\n') : '',
                        report?.problems.length ? `结构未过：\n` + report.problems.map(l => `  · ${l}`).join('\n') : '',
                    ].filter(Boolean).join('\n')
                    return fail([
                        `拆解失败：${attempts} 次尝试均未通过自检，未落盘（旧语义文件未改动）`,
                        `源文件：${file}`,
                        detail || '原因未知',
                    ].join('\n'))
                }

                // ── 4. 落盘 ──
                const outPath = semanticPathFor(file, path)
                await fs.mkdir(path.dirname(outPath), { recursive: true })
                await fs.writeFile(outPath, noteText.replace(/^\uFEFF/u, ''), 'utf-8')

                // ── 5. 回报 ──
                const out = [
                    `已划分 ${report.groupCount} 组，共 ${report.noteCount} 句`,
                    `源文件：${file}`,
                    `输出：${outPath}`,
                    `保真：通过（${report.noteCount} 行逐行对上原文）`,
                    `覆盖：通过（源文 ${report.sentenceCount} 句）`,
                    `结构：通过（一句一行、组间一个空行）`,
                ]
                if (attempts > 1) out.push(`注：第 ${attempts} 次尝试才通过自检`)
                return ok(out.join('\n'))
            } catch (err) {
                return fail(`拆解失败：${err?.message ?? err}`)
            }
        },
    })
}

// ─── check_notes ───

export function makeCheckNotesTool() {
    return defineTool({
        name: 'check_notes',
        description: `检查语义文件与源文件是否一致。只读，不写盘。
【检查项】
- 一句一行：每个非空行必须正好是源文的一句，且行序与正文一致
- 保真：行内文字与对应源句逐字相同（只忽略空白差异）
- 覆盖：源文每句都进了语义文件，不多不少、不重复
- 结构：组与组之间恰好一个空行，无连续空行
【参数】
- file：源文件绝对路径，必填。
- note：语义文件绝对路径，可选；缺省取 源文件同目录/语义/<主名>-语义.txt。`,
        parameters: {
            file: {
                type: 'string',
                required: true,
                description: '源文件绝对路径',
            },
            note: {
                type: 'string',
                description: '语义文件绝对路径（可选，缺省取 语义/<主名>-语义.txt）',
            },
        },
        output: {
            // 检查的「成没成」有两层，必须分开：
            //   ok     —— 这次检查跑完了没有（读不到文件才是 false）
            //   passed —— 语义文件合不合格（这是结论，不是失败；ok=false 时不填）
            // 命令要的是 passed；拿文案去猜「结论：通过」是本末倒置。
            schema: {
                type: 'object',
                properties: {
                    ok: { type: 'boolean', required: true, description: '这次检查跑完了没有' },
                    passed: { type: 'boolean', description: '语义文件合不合格（ok=false 时不填）' },
                    text: { type: 'string', required: true, description: '给人看的整段说明' },
                },
                additionalProperties: false,
            },
            render: (_args, value) => [{ type: 'text', text: value.text }],
        },

        async execute(args) {
            try {
                const file = String(args?.file ?? '').trim()
                if (!file) return fail('检查失败：缺少 file 参数（源文件绝对路径）')
                if (!path.isAbsolute(file)) return fail(`检查失败：file 必须是绝对路径（${file}）`)

                const body = await fs.readFile(file, 'utf-8').catch(() => null)
                if (body === null) return fail(`检查失败：源文件读不了（${file}）`)

                const notePath = args?.note
                    ? String(args.note).trim()
                    : semanticPathFor(file, path)
                if (!path.isAbsolute(notePath)) {
                    return fail(`检查失败：note 必须是绝对路径（${notePath}）`)
                }
                const noteText = await fs.readFile(notePath, 'utf-8').catch(() => null)
                if (noteText === null) return fail(`检查失败：语义文件读不了（${notePath}）`)

                const r = checkNotes(body, noteText)

                const out = [
                    `源文件：${file}（${r.sentenceCount} 句）`,
                    `语义文件：${notePath}（${r.noteCount} 行 / ${r.groupCount} 组）`,
                ]
                out.push(r.bad.length
                    ? `保真：${r.bad.length} 行对不上源文（改字/编造/错位）\n` + r.bad.map(l => `  · ${l}`).join('\n')
                    : '保真：全部逐行对得上')
                out.push(r.missing.length
                    ? `覆盖：缺 ${r.missing.length} 句\n` + r.missing.map(s => `  · ${s}`).join('\n')
                    : '覆盖：无漏句')
                out.push(r.problems.length
                    ? `结构：${r.problems.length} 处问题\n` + r.problems.map(p => `  · ${p}`).join('\n')
                    : '结构：一句一行、组间一个空行')
                out.push(r.ok ? '结论：通过' : '结论：未通过——请重跑 decompose')
                return { ok: true, passed: r.ok, text: out.join('\n') }
            } catch (err) {
                return fail(`检查失败：${err?.message ?? err}`)
            }
        },
    })
}
