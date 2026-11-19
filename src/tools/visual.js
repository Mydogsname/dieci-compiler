import fs from 'node:fs/promises'
import path from 'node:path'
import { defineTool } from '@deepseek-ai/dsh-tools'
import { callModel } from '../core/llm.js'
import { parseModelJson } from '../core/json.js'
import { readNotes } from '../core/material.js'
import { OUT_DIR, workspaceRoot } from '../core/paths.js'
import { ok, fail, TEXT_OUTPUT } from '../core/result.js'
import { workspaceName } from '../core/text.js'
import { assembleVisual, parseEntries, renderEntries } from '../core/visual.js'

/**
 * visual —— 注释表 → 画面专用注释表（骨架）。
 *
 * 给 render 做执行者之前，先把「画面词」从注释表里筛出来：模型逐词判「画 / 不画」，
 * 画 的词条逐字原样保留，不画 的词连同理由只进面板。产物与注释表同构，
 * render 显式读它，不需要知道「哪些词不该画」。
 *
 * 骨架阶段只搭结构：判定口径与失败策略留了 TODO，细节确认后再收口。
 */

const SYSTEM = `你在做画面筛选。给你一张注释表：每个词条是「词：原句」，缩进续行属于同一条。

逐词判断：这个词在画面里能不能指出位置和大小。
- 能：报 画。
- 不能：报 不画，并给一句理由（任何没有位置和形状的词都算，不限于某一类）。

只报判定，不抄原句、不解释、不写别的字段。
直接输出 JSON：{ "verdicts": [ { "term": "词", "画": true, "why": "可不写" } ] }`

// TODO（细节待定）：
// · 判定口径要不要写死示例（光线 / 色彩 / 氛围 / 主体 不画，黑色扩散 画）？
// · 缺判定是 fail 不落盘，还是只告警？
// · 要不要回炉重判？

/** 校验器：verdicts 数组，每项 { term, 画: boolean, why?: string } */
function checkVerdicts(v) {
    if (!v || typeof v !== 'object' || Array.isArray(v)) throw new Error('顶层不是对象')
    if (!Array.isArray(v.verdicts)) throw new Error('verdicts 不是数组')
    for (const [i, d] of v.verdicts.entries()) {
        if (!d || typeof d !== 'object') throw new Error(`verdicts[${i}] 不是对象`)
        if (typeof d.term !== 'string' || !d.term.trim()) throw new Error(`verdicts[${i}].term 缺失`)
        if (typeof d.画 !== 'boolean') throw new Error(`verdicts[${i}].画 不是布尔`)
    }
    return v
}

export function makeVisualTool({ ctx } = {}) {
    return defineTool({
        name: 'visual',
        description: `画面筛选（visual）：读注释表，逐词判「画/不画」，把画面词逐字原样收成一张画面专用注释表。
【参数】
- note：注释表绝对路径数组，可选；缺省扫 <工作区>\\叠词\\ 下全部 *-注释.txt。
- out：画面注释表落盘路径，可选；缺省 <工作区>\\叠词\\<工作区名>-画面.txt（不带 -注释 后缀，免得被默认扫描卷进去）。
【产物】
- 画面注释表：只含 画 的词条，格式与注释表同构，句子逐字原样。
- 面板：不画 的词 + 理由；缺判定、越界判定、重复判定的计数。
【纪律】
- 模型只报判定，词条句子由代码回填，杜绝改字。
- 每个词恰好一个判定；缺判定不落盘（骨架阶段）。
- 本工具不出成品；渲染请交给 render。`,
        parameters: {
            note: {
                type: 'array',
                items: { type: 'string' },
                description: '注释表绝对路径数组（可选；缺省扫 叠词\\ 下全部 *-注释.txt）',
            },
            out: {
                type: 'string',
                description: '画面注释表落盘路径（可选；缺省 叠词\\<工作区名>-画面.txt）',
            },
        },
        output: TEXT_OUTPUT,

        async execute(args, exec) {
            try {
                const outArg = String(args?.out ?? '').trim()
                if (outArg && !path.isAbsolute(outArg)) {
                    return fail(`画面筛选失败：out 必须是绝对路径（${outArg}）`)
                }

                const root = workspaceRoot(exec, ctx)
                const { paths, texts, terms } = await readNotes(root, args?.note)
                if (!texts.length) {
                    return fail(`画面筛选失败：${path.join(root, OUT_DIR)} 下没有注释表。请先跑 /dieci 或调用 supplement。`)
                }

                const ask = [
                    `【注释表】共 ${terms.length} 个词：${terms.join('、')}`,
                    '',
                    texts.join('\n\n'),
                ].join('\n')

                const r = await callModel(ctx, exec, SYSTEM, ask, {
                    advice: '判不完：把注释表拆成两三张分别 visual。',
                })
                if (!r.ok) return fail(`画面筛选失败：${r.error}`)

                let parsed
                try {
                    parsed = parseModelJson(r.text, checkVerdicts)
                } catch (err) {
                    return fail(`画面筛选失败：${err?.message ?? err}`)
                }

                const entries = texts.flatMap(t => parseEntries(t))
                const assembled = assembleVisual(entries, parsed.verdicts)

                if (assembled.missing.length) {
                    return fail([
                        `画面筛选失败：这些词没有判定（${assembled.missing.join('、')}），未落盘。`,
                        '骨架阶段先这样：补判定后重跑，或把注释表拆小。',
                    ].join('\n'))
                }

                const outPath = outArg || path.join(root, OUT_DIR, `${workspaceName(root)}-画面.txt`)
                await fs.mkdir(path.dirname(outPath), { recursive: true })
                await fs.writeFile(outPath, renderEntries(assembled.entries), 'utf-8')

                const notes = []
                if (assembled.unknown.length) {
                    notes.push(`判定里有注释表没有的词：${assembled.unknown.join(' / ')}（已忽略）`)
                }
                if (assembled.duplicated.length) {
                    notes.push(`同一个词判了多次，只取第一个：${assembled.duplicated.join(' / ')}`)
                }

                const lines = [
                    `注释表：${paths.map(p => path.basename(p)).join(' / ')}（${terms.length} 个词）`,
                    `画面词：${assembled.entries.length} 个 —— ${assembled.entries.map(e => e.term).join('、') || '（无）'}`,
                    ...(assembled.skipped.length
                        ? ['不画：', ...assembled.skipped.map(s => `  · ${s.term}${s.why ? ` —— ${s.why}` : ''}`)]
                        : ['不画：无']),
                    `落盘：${outPath}`,
                    ...notes.map(n => `注：${n}`),
                    '',
                    '下一步：把这个文件交给 render（显式传 note）。',
                ]
                return ok(lines.join('\n'))
            } catch (err) {
                return fail(`画面筛选失败：${err?.message ?? err}`)
            }
        },
    })
}
