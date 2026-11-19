/**
 * 块 → HTML。
 *
 * 模型只给结构：一层层套着的块，每个块一个词，位置和大小用百分比。
 * 样式（边框、字体、白底）全由这里注入——模型连颜色、线宽、类名都没有。
 *
 * 契约：
 *   {
 *     "画布": [900, 640],                       // 可选，只管宽高比
 *     "块": [
 *       { "词": "天空", "x": 0, "y": 0, "w": 100, "h": 45 },
 *       { "词": "河面", "x": 0, "y": 45, "w": 100, "h": 55,
 *         "内": [ { "词": "金鱼", "x": 30, "y": 30, "w": 40, "h": 30 } ] }
 *     ]
 *   }
 *
 *   x / y / w / h 都是百分比：0~100，相对于「装着它的那个块」，顶层相对于画布。
 *   嵌套就是「一层层来」：内层是外层的子块，坐标系也跟着走。
 *
 * 纯函数，不碰 fs、不调模型，可直接单测。
 */

/** 嵌套最多几层 */
export const MAX_DEPTH = 3

/** 块数上限（含嵌套） */
export const BLOCKS_MAX = 24

/** 数字写进样式：最多一位小数 */
const n1 = v => String(Math.round(v * 10) / 10)

const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v))

/** 有限数才收 */
function num(v) {
    const x = typeof v === 'number' ? v : Number(v)
    return Number.isFinite(x) ? x : null
}

/** HTML 转义：词是模型给的，可能带尖括号 */
function esc(s) {
    return String(s).replace(/&/gu, '&amp;').replace(/</gu, '&lt;').replace(/>/gu, '&gt;').replace(/"/gu, '&quot;')
}

/** 画布：两个正数，宽高比用 */
function normalizeCanvas(v) {
    const arr = Array.isArray(v) ? v : typeof v === 'string' ? v.trim().split(/[\s,x×]+/u) : null
    const fallback = [900, 640]
    if (!arr || arr.length < 2) return fallback
    const [w, h] = arr.map(num)
    if (!(w > 0) || !(h > 0)) return fallback
    return [clamp(w, 100, 4000), clamp(h, 100, 4000)]
}

/**
 * 一个块：合格返回归一后的对象，不合格返回 { why }。
 * @param {unknown} raw
 * @param {number} depth 当前层（顶层是 1）
 * @param {{ count: number }} tally 全局块数
 */
function normalizeBlock(raw, depth, tally) {
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return { why: '不是对象' }

    const term = String(raw.词 ?? raw.name ?? raw.id ?? '').trim()
    if (!term) return { why: '缺词' }
    if (term.length > 20) return { why: `词太长（${term.slice(0, 20)}…）` }

    const x = num(raw.x)
    const y = num(raw.y)
    const w = num(raw.w)
    const h = num(raw.h)
    if ([x, y, w, h].some(v => v === null)) return { why: `${term} 的 x/y/w/h 里有不是数字的` }
    if (w <= 0 || h <= 0) return { why: `${term} 的 w/h 必须大于 0` }

    const bx = clamp(x, 0, 100)
    const by = clamp(y, 0, 100)
    const bw = clamp(w, 0.5, 100 - bx)      // 别越出父块
    const bh = clamp(h, 0.5, 100 - by)
    if (bw <= 0 || bh <= 0) return { why: `${term} 落在父块外面了` }

    tally.count++
    if (tally.count > BLOCKS_MAX) return { why: `超过 ${BLOCKS_MAX} 块的上限` }

    const out = { term, x: bx, y: by, w: bw, h: bh, inner: [] }

    if (raw.内 !== undefined) {
        if (!Array.isArray(raw.内)) return { why: `${term} 的「内」不是数组` }
        if (depth >= MAX_DEPTH) {
            tally.notes.push(`${term} 下面的东西超过 ${MAX_DEPTH} 层，没排进去`)
        } else {
            for (const child of raw.内) {
                const r = normalizeBlock(child, depth + 1, tally)
                if (r.block) out.inner.push(r.block)
                else tally.notes.push(`${term} 里面有一块没排上：${r.why}`)
            }
        }
    }

    return { block: out }
}

/**
 * 解析模型的输出。容忍代码块围栏、前后废话、被截断的尾巴。
 * @param {unknown} raw
 * @returns {{ viewBox: number[], blocks: any[], dropped: {index:number, why:string}[], count: number, depth: number, repaired: boolean }}
 */
export function parseBlocks(raw) {
    const text = String(raw ?? '')
        .replace(/^\uFEFF/u, '')
        .trim()
        .replace(/^```[a-z]*\s*/iu, '')
        .replace(/```\s*$/u, '')
        .trim()

    if (!text) throw new Error('模型没有输出任何内容')

    const start = text.indexOf('{')
    const end = text.lastIndexOf('}')
    const body = start !== -1 && end > start ? text.slice(start, end + 1) : ''

    let first
    for (const candidate of [text, body].filter(Boolean)) {
        try {
            return { ...normalize(JSON.parse(candidate)), repaired: false }
        } catch (err) {
            first = first ?? err
        }
    }

    // 截断抢救：从最后一个 } 处补齐括号，保住前面画完的块
    if (body) {
        const cut = body.slice(0, body.lastIndexOf('}') + 1)
        if (cut) {
            try {
                return { ...normalize(JSON.parse(`${cut}]}`)), repaired: true }
            } catch {
                // 修不出来，照旧报错
            }
        }
    }

    throw new Error(`模型返回的 JSON 不合格：${first?.message ?? first}\n原始输出：${text.slice(0, 500)}`)
}

/** 校验并归一模型给的整个对象 */
function normalize(v) {
    if (!v || typeof v !== 'object' || Array.isArray(v)) throw new Error('顶层不是对象')

    const list = v.块 ?? v.blocks
    if (!Array.isArray(list)) throw new Error('没有「块」数组')

    const tally = { count: 0, notes: [] }
    const blocks = []
    const dropped = []
    list.forEach((raw, i) => {
        const r = normalizeBlock(raw, 1, tally)
        if (r.block) blocks.push(r.block)
        else dropped.push({ index: i + 1, why: r.why })
    })

    const depth = (bs) => bs.reduce((d, b) => Math.max(d, 1 + (b.inner.length ? depth(b.inner) : 0)), 0)
    return {
        viewBox: normalizeCanvas(v.画布 ?? v.canvas),
        blocks,
        dropped,
        notes: tally.notes,
        count: tally.count,
        depth: depth(blocks),
    }
}

/** 页面样式：只给边框、字体、白底，不碰颜色 */
const PAGE_CSS = [
    'html,body{margin:0;background:#fff}',
    'body{padding:24px}',
    '.画{position:relative;margin:0 auto;border:1px solid #000;box-sizing:border-box;background:#fff}',
    '.块{position:absolute;border:1px solid #000;box-sizing:border-box;overflow:hidden}',
    '.签{position:absolute;left:3px;top:1px;font:12px/1.3 system-ui,"Microsoft YaHei",sans-serif;color:#000;white-space:nowrap}',
].join('\n')

function emit(b) {
    const style = `left:${n1(b.x)}%;top:${n1(b.y)}%;width:${n1(b.w)}%;height:${n1(b.h)}%`
    const kids = b.inner.map(emit).join('')
    return `<div class="块" style="${style}"><span class="签">${esc(b.term)}</span>${kids}</div>`
}

/**
 * 块 → 一页 HTML 里的那一段（嵌套 div）。
 * @param {{ viewBox: number[], blocks: any[] }} spec
 * @returns {string}
 */
export function toHtml({ viewBox, blocks }) {
    const [w, h] = viewBox
    return [
        `<div class="画" style="width:${n1(w)}px;aspect-ratio:${n1(w)}/${n1(h)}">`,
        ...blocks.map(emit),
        '</div>',
    ].join('\n')
}

/** 块的清单：按嵌套顺序列出来，一行一层 */
export function listBlocks(blocks) {
    const out = []
    const walk = (bs, level) => {
        for (const b of bs) {
            out.push(`${'　'.repeat(level)}${b.term}`)
            walk(b.inner, level + 1)
        }
    }
    walk(blocks, 0)
    return out
}

/** 所有块里的词（去重，保持顺序） */
export function blockTerms(blocks) {
    const out = []
    const walk = bs => {
        for (const b of bs) {
            if (!out.includes(b.term)) out.push(b.term)
            walk(b.inner)
        }
    }
    walk(blocks)
    return out
}

/** 同一个词出现了几次 */
export function repeatedTerms(blocks) {
    const count = new Map()
    const walk = bs => {
        for (const b of bs) {
            count.set(b.term, (count.get(b.term) ?? 0) + 1)
            walk(b.inner)
        }
    }
    walk(blocks)
    return [...count.entries()].filter(([, c]) => c > 1).map(([t, c]) => `${t}×${c}`)
}
