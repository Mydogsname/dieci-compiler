import fs from 'node:fs/promises'
import path from 'node:path'
import { defineTool } from '@deepseek-ai/dsh-tools'
import { callModel } from '../core/llm.js'
import { blockTerms, listBlocks, parseBlocks, repeatedTerms, toHtml } from '../core/blocks.js'
import { readNotes } from '../core/material.js'
import { OUT_DIR, workspaceRoot } from '../core/paths.js'
import { ok, fail, TEXT_OUTPUT } from '../core/result.js'
import { themeFileName, workspaceName } from '../core/text.js'

/**
 * render —— 注释表 → 一页 HTML：一层层套着的块，每个块一个词。
 *
 * 模型只给结构（谁在哪、多大、套在谁里面），样式全由 blocks.js 注入：
 * 边框、字体、白底，没有颜色、没有线宽、没有类名。
 *
 * 为什么不是 SVG：曲线这个门一开，模型就用重复形状去表达「深浅、扩散、纹理」——
 * 实测出现过 118 个同心椭圆、150 条重复波形线。块的表达能力只有矩形，
 * 那些图案从根上没有出口，也不需要颜色。
 */

const SYSTEM = `你在用「块」把注释表里的东西摆出来，像一张线框示意图。只输出 JSON。

{ "画布": [900, 640],
  "块": [
    { "词": "大的区域", "x": 0, "y": 0, "w": 100, "h": 100 },
    { "词": "主体", "x": 30, "y": 30, "w": 40, "h": 40,
      "内": [ { "词": "从属物", "x": 55, "y": 0, "w": 45, "h": 100 } ] },
    { "词": "角落物", "x": 15, "y": 70, "w": 20, "h": 20 }
  ]
}

规矩：
- 一个词一个块，「词」用注释表里的词，不要自己造。
- 画面表里的每个词都必须有块，一块一个词，不许漏、不许否决。说不出精确位置和形状的词，贴着它所属的东西或它所在的那片区域放块，大小可以粗一点。
- 位置优先从注释里找：句子里写了它在哪（在谁上面/旁边/里面、在什么前后、什么方向），就照句子摆——句子是画面位置的依据。句子里没写位置的，再按画面视角补——让它在画里合理（别悬空、别和别的词挤成一条横带）。
- x、y、w、h 是百分比（0~100），相对于外面那个块；最外层相对于画布。x+w 不要超过 100。
- 东西在谁里面，就写进谁的「内」，最多 3 层。
- 块越大越先写（先大的、后小的）。
- 不要颜色，块只有边框和词。

只输出 JSON 本身，不要围栏、不要解释。`

const PAGE_CSS = [
    'html,body{margin:0;background:#fff}',
    'body{padding:24px}',
    '.画{position:relative;margin:0 auto;border:1px solid #000;box-sizing:border-box;background:#fff}',
    '.块{position:absolute;border:1px solid #000;box-sizing:border-box;overflow:hidden}',
    '.签{position:absolute;left:3px;top:1px;font:12px/1.3 system-ui,"Microsoft YaHei",sans-serif;color:#000;white-space:nowrap}',
].join('\n')

/** 拼页面：外壳 + 一块画布 */
function page(theme, body) {
    const title = (theme || '画面').replace(/[<>&]/gu, '')
    return [
        '<!doctype html>',
        '<html lang="zh">',
        '<head>',
        '<meta charset="utf-8">',
        `<title>${title}</title>`,
        `<style>\n${PAGE_CSS}\n</style>`,
        '</head>',
        '<body>',
        body,
        '</body>',
        '</html>',
        '',
    ].join('\n')
}

export function makeRenderTool({ ctx } = {}) {
    return defineTool({
        name: 'render',
        description: `画面渲染：读注释表，把里面的东西摆成一层层套着的块（一页 HTML）。
【参数】
- note：注释表绝对路径数组，可选。缺省扫 <工作区>\\叠词\\ 下全部 *-注释.txt。
- out：HTML 落盘路径，可选。缺省 <工作区>\\叠词\\<工作区名>[-<主题>]\\画面.html。
- theme：主题，可选，只影响缺省落点名。
【产物】
- 单个 HTML 文件（CSS 内联），浏览器打开就能看：白底、黑框、每块标着词。
【纪律】
- 模型只报块（词 + 百分比位置大小 + 嵌套），样式由代码注入，不用它算颜色。
- 一个词一个块，画面表里的每个词都必须有块——执行者不否决；说不出精确位置的，贴所属区域放块。
- 先大的后小的；嵌套最多 3 层。`,
        parameters: {
            note: {
                type: 'array',
                items: { type: 'string' },
                description: '注释表绝对路径数组（可选；缺省扫 叠词\\ 下全部 *-注释.txt）',
            },
            out: {
                type: 'string',
                description: 'HTML 落盘路径（可选）',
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
                if (outArg && !path.isAbsolute(outArg)) return fail(`渲染失败：out 必须是绝对路径（${outArg}）`)

                // ── 1. 读注释表 ──
                const { paths, texts, terms } = await readNotes(root, args?.note)
                if (!texts.length) {
                    return fail(`渲染失败：${path.join(root, OUT_DIR)} 下没有注释表。请先跑 /dieci。`)
                }

                const ask = [
                    theme ? `【主题】${theme}` : '',
                    `【注释表】共 ${terms.length} 个词：${terms.join('、')}`,
                    '',
                    texts.join('\n\n'),
                ].filter(Boolean).join('\n')

                // ── 2. 一次排完 ──
                const r = await callModel(ctx, exec, SYSTEM, ask, {
                    advice: [
                        '排不完。两条路：',
                        '1. 把注释表拆成两三张，分别 render；',
                        '2. 少放几块，只留主要的。',
                    ].join('\n'),
                })

                let raw = ''
                if (r.ok) raw = r.text
                else if (r.kind === 'truncated' && r.text) raw = r.text
                else return fail(`渲染失败：${r.error}`)

                let spec
                try {
                    spec = parseBlocks(raw)
                } catch (err) {
                    const head = r.ok ? '' : `${r.error}\n\n`
                    return fail(`渲染失败：${head}${err?.message ?? err}`)
                }

                if (!spec.blocks.length) {
                    const why = spec.dropped.slice(0, 5).map(d => `  · 第 ${d.index} 项：${d.why}`).join('\n')
                    return fail(`渲染失败：一个合格的块都没有（丢弃 ${spec.dropped.length} 个）。\n${why}`)
                }

                // ── 3. 拼页面、落盘 ──
                const html = page(theme, toHtml(spec))

                const name = theme
                    ? `${workspaceName(root)}-${themeFileName(theme)}`
                    : workspaceName(root)
                const outPath = outArg || path.join(root, OUT_DIR, name, '画面.html')
                await fs.mkdir(path.dirname(outPath), { recursive: true })
                await fs.writeFile(outPath, html, 'utf-8')

                // ── 4. 回报 ──
                const notes = []
                if (spec.repaired) notes.push('输出被截断，只排了截断之前的部分')

                // 块与注释表对账：只报差集，不替模型解释原因
                const near = (a, b) => a.includes(b) || b.includes(a)
                const drawn = blockTerms(spec.blocks)
                const missing = terms.filter(t => !drawn.some(d => near(d, t)))
                const extra = drawn.filter(d => !terms.some(t => near(d, t)))
                if (missing.length) notes.push(`注释表有、块里没有：${missing.join(' / ')}`)
                if (extra.length) notes.push(`块里有、注释表没有：${extra.join(' / ')}（模型自己加的，核对一下）`)

                const dup = repeatedTerms(spec.blocks)
                if (dup.length) notes.push(`同一个词放了多个块：${dup.join(' / ')}`)

                for (const note of spec.notes ?? []) notes.push(note)

                if (spec.dropped.length) {
                    notes.push(`丢弃 ${spec.dropped.length} 个不合格的块：`)
                    for (const d of spec.dropped.slice(0, 5)) notes.push(`  · 第 ${d.index} 项：${d.why}`)
                    if (spec.dropped.length > 5) notes.push(`  · 还有 ${spec.dropped.length - 5} 个同类问题`)
                }

                return ok([
                    `注释表：${paths.map(p => path.basename(p)).join(' / ')}（${terms.length} 个词）`,
                    `块：${spec.count} 个，${spec.depth} 层`,
                    ...listBlocks(spec.blocks).map(l => `  ${l}`),
                    `落盘：${outPath}`,
                    ...notes.map(n => `注：${n}`),
                    '',
                    '双击打开就能看。',
                ].join('\n'))
            } catch (err) {
                return fail(`渲染失败：${err?.message ?? err}`)
            }
        },
    })
}
