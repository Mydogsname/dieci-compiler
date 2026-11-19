/**
 * 画面注释表的纯函数（骨架）。
 *
 * visual 的产物是一张「只含画面词的注释表」：词条格式与 dieci / supplement 完全一致，
 * 句子逐字原样，不增不减。哪个词算画面由模型在 tools/visual.js 里判；
 * 这里只做确定性的事：解析词条、按判定对账、组装文本、报告问题。
 *
 * 纪律：本文件不碰 fs、不调模型，可直接单测。
 */

import { squash } from './text.js'

/** 顶格词条行：词：首句（与 core/text.js 的 noteTerms 同一口径） */
const ENTRY_LINE = /^([^：:\s][^：:]{0,19})[:：]\s*\S/u

/**
 * 注释表 → 词条数组：词 + 原样句子行（首行即「词：句」，续行以空白开头）。
 * 空行与无法识别的行跳过；无主的缩进行丢弃。
 * @param {string} text
 * @returns {Array<{ term: string, lines: string[] }>}
 */
export function parseEntries(text) {
    const entries = []
    let cur = null
    for (const raw of String(text ?? '').split('\n')) {
        if (!raw.trim()) continue
        if (/^\s/u.test(raw)) {
            if (cur) cur.lines.push(raw)
            continue
        }
        const m = ENTRY_LINE.exec(raw)
        if (!m) {
            cur = null
            continue
        }
        cur = { term: m[1].trim(), lines: [raw] }
        entries.push(cur)
    }
    return entries
}

/**
 * 词条数组 → 注释表文本：句子逐字原样，词条之间不空行（与 dieci 的 renderAnnotation 同构）。
 * @param {Array<{ term: string, lines: string[] }>} entries
 * @returns {string}
 */
export function renderEntries(entries) {
    const lines = entries.flatMap(e => e.lines)
    return lines.length ? lines.join('\n') + '\n' : ''
}

/**
 * 词条 + 模型判定 → 画面词条 / 不画清单 / 问题清单。
 *
 * 判定用 squash 对账：模型把词写成「黑色 扩散」也认。
 * 每个词恰好一个判定：缺判定的进 missing，越界的进 unknown，重复的进 duplicated。
 *
 * @param {Array<{ term: string, lines: string[] }>} entries 注释表里的词条
 * @param {Array<{ term: string, 画: boolean, why?: string }>} verdicts 模型判定
 * @returns {{
 *   entries: Array<{ term: string, lines: string[] }>,
 *   skipped: Array<{ term: string, why: string }>,
 *   missing: string[],
 *   unknown: string[],
 *   duplicated: string[],
 * }}
 */
export function assembleVisual(entries, verdicts) {
    const map = new Map()
    const duplicated = []
    for (const v of verdicts ?? []) {
        const key = squash(v.term)
        if (map.has(key)) {
            duplicated.push(String(v.term).trim())
            continue
        }
        map.set(key, v)
    }

    const kept = []
    const skipped = []
    const missing = []
    for (const e of entries) {
        const v = map.get(squash(e.term))
        if (!v) {
            missing.push(e.term)
            continue
        }
        if (v.画 === true) kept.push(e)
        else skipped.push({ term: e.term, why: String(v.why ?? '').trim() })
    }

    const known = new Set(entries.map(e => squash(e.term)))
    const unknown = []
    for (const v of verdicts ?? []) {
        const t = String(v.term).trim()
        if (!known.has(squash(t)) && !unknown.includes(t)) unknown.push(t)
    }

    return { entries: kept, skipped, missing, unknown, duplicated }
}
