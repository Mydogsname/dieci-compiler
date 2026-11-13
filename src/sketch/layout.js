import fs from 'node:fs/promises'
import path from 'node:path'
import { defineTool } from '@deepseek-ai/dsh-tools'
import { callModel } from '../core/llm.js'
import { scanNotes } from '../core/material.js'
import { parseLayout, validateLayout, renderLayout, systemFor } from './lexicon.js'
import { OUT_DIR, workspaceRoot } from '../core/paths.js'
import { ok, fail, TEXT_OUTPUT } from '../core/result.js'
import { noteTerms, workspaceName, themeFileName } from '../core/text.js'

/**
 * layout —— 注释表 → 画面注释文件。
 *
 * 注释文件是语义的「空间投影」，和注释表同级：注释表答「哪些句子属于同一个词」，
 * 注释文件答「这个词在画面上是什么、在哪、多大、什么颜色」。
 *
 * 本工具只做这一步，产物是中间物：
 *   注释表 ──layout──> 注释文件 ──（编译器，未实现）──> HTML/CSS ──> 草图
 *
 * 纪律：
 *   · 模型只填词表里的词，不许写数字、百分比、px——数字留给编译器查表；
 *   · 每块必须写 `源`，原句照抄，查不到就丢块；
 *   · 父子要双向声明（父的「里面」+ 子的「位置」），单边认亲一律丢；
 *   · 丢弃与忽略一律回面板，不静默。
 */

/** 统计每种 kind 的块数，回面板用 */
function countByKind(blocks) {
    const m = new Map()
    for (const b of blocks) m.set(b.kind, (m.get(b.kind) ?? 0) + 1)
    return [...m.entries()].map(([k, n]) => `${n} ${k}`).join(' / ')
}

export function makeLayoutTool({ ctx } = {}) {
    return defineTool({
        name: 'layout',
        description: `画面注释：读注释表，为每个**能看见轮廓**的词写一块画面注释（是什么 / 里面 / 位置 / 大小 / 颜色 / 边 / 层 / 源）。
【参数】
- note：注释表绝对路径数组，可选。缺省扫 <工作区>\\叠词\\ 下全部 *-注释.txt，<工作区名>-注释.txt 置顶。
- out：注释文件落盘路径，可选。缺省 <工作区>\\叠词\\<工作区名>[-<主题>]\\注释文件.txt。
- theme：主题，可选，只影响缺省落点名。
【产物】
- 注释文件：一块一个词，字段为词表里的词，块尾「源」写出处原句。
【纪律】
- 只画实体：光、影、色彩、氛围这类说不清边界的不成块，留给提示词。
- 模型只填词，不写数字；位置、大小、颜色最终由编译器查表换算。
- 每块必须能溯源到注释表原句，查不到就丢。
- 父子要双向声明，单边认亲一律丢。
- 丢弃、忽略、被丢弃的字段，全部回面板。
- 本工具不出 HTML/CSS；下一步才是编译。`,
        parameters: {
            note: {
                type: 'array',
                items: { type: 'string' },
                description: '注释表绝对路径数组（可选；缺省扫 叠词\\ 下全部 *-注释.txt）',
            },
            out: {
                type: 'string',
                description: '注释文件落盘路径（可选；缺省 叠词\\<工作区名>[-<主题>]\\注释文件.txt）',
            },
            theme: {
                type: 'string',
                description: '主题（可选），只影响缺省落点名',
            },
        },
        output: TEXT_OUTPUT,

        async execute(args, exec) {
            try {
                const root = workspaceRoot(exec, ctx)
                const theme = String(args?.theme ?? '').trim()

                const outArg = String(args?.out ?? '').trim()
                if (outArg && !path.isAbsolute(outArg)) {
                    return fail(`注释失败：out 必须是绝对路径（${outArg}）`)
                }

                // ── 1. 定注释表 ──
                const given = []
                if (Array.isArray(args?.note)) {
                    for (const p of args.note) {
                        const v = String(p ?? '').trim()
                        if (!v) continue
                        if (!path.isAbsolute(v)) return fail(`注释失败：note 里必须全是绝对路径（${v}）`)
                        given.push(v)
                    }
                }
                let notePaths = given.length ? [...new Set(given)] : await scanNotes(root)
                if (!notePaths.length) {
                    return fail(`注释失败：${path.join(root, OUT_DIR)} 下没有任何注释表（*-注释.txt）。请先跑 /dieci 或 /supplement。`)
                }

                // ── 2. 读注释表，拼成一份 ──
                const parts = []
                for (const p of notePaths) {
                    const raw = await fs.readFile(p, 'utf-8').catch(() => null)
                    if (raw === null) return fail(`注释失败：注释表读不了（${p}）`)
                    if (!raw.trim()) return fail(`注释失败：注释表是空的（${p}）`)
                    parts.push({ path: p, text: raw.trim() })
                }
                const material = parts.map(p => p.text).join('\n\n')
                const terms = [...new Set(parts.flatMap(p => noteTerms(p.text)))]
                if (!terms.length) {
                    return fail(`注释失败：注释表里没有条目（${notePaths.join('、')}）。请先跑 /dieci 或 /supplement。`)
                }

                // ── 3. 调模型：写注释文件 ──
                const prompt = [
                    `【注释表】共 ${parts.length} 层、${terms.length} 个词：${terms.join('、')}`,
                    '',
                    material,
                ].join('\n')

                const r = await callModel(ctx, exec, systemFor(), prompt)
                if (!r.ok) return fail(`注释失败：${r.error}`)

                // ── 4. 解析 + 八条校验 ──
                const rawBlocks = parseLayout(r.text)
                if (!rawBlocks.length) {
                    return fail(`注释失败：模型没有写出任何块\n原始输出：${r.text.slice(0, 400)}`)
                }
                const { blocks, dropped, warnings } = validateLayout(rawBlocks, material)
                if (!blocks.length) {
                    return fail([
                        '注释失败：全部块都被丢弃',
                        ...dropped.map(d => `  · ${d.name}：${d.why}`),
                        '',
                        `原始输出：${r.text.slice(0, 600)}`,
                    ].join('\n'))
                }

                // ── 5. 落盘 ──
                const defaultName = theme
                    ? `${workspaceName(root)}-${themeFileName(theme)}`
                    : workspaceName(root)
                const outPath = outArg || path.join(root, OUT_DIR, defaultName, '注释文件.txt')

                const text = renderLayout(blocks)
                try {
                    await fs.mkdir(path.dirname(outPath), { recursive: true })
                    await fs.writeFile(outPath, text, 'utf-8')
                } catch (err) {
                    return fail(`注释失败：注释文件写不进（${outPath}）\n${err?.message ?? err}`)
                }

                // ── 6. 面板 ──
                const lines = [
                    `注释表：${notePaths.map(p => path.basename(p)).join(' / ')}（${terms.length} 个词）`,
                    `已写 ${blocks.length} 块：${countByKind(blocks)}`,
                    '',
                    '—— 注释文件 ——',
                    text.trimEnd(),
                    '',
                    `落盘：${outPath}`,
                ]

                if (dropped.length) {
                    lines.push('', `丢弃 ${dropped.length} 块：`)
                    for (const d of dropped) lines.push(`  · ${d.name} —— ${d.why}`)
                }
                if (warnings.length) {
                    lines.push('', `忽略 ${warnings.length} 个字段：`)
                    for (const w of warnings) lines.push(`  · ${w}`)
                }

                const missing = terms.filter(t => !blocks.some(b => b.name === t))
                if (missing.length) {
                    lines.push('', `这些词没有成块（若是有轮廓的实体，说明漏了）：${missing.join('、')}`)
                }

                return ok(lines.join('\n'))
            } catch (err) {
                return fail(`注释失败：${err?.message ?? err}`)
            }
        },
    })
}
