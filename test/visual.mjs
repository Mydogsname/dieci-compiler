/**
 * 画面注释表的测试：core/visual.js 是「逐字保真」的护栏，改坏了不会报错，只会悄悄改字。
 *
 * 覆盖：
 *   · 词条解析（顶格条目、缩进续行、无主续行）
 *   · 逐字组装（与输入一字不差）
 *   · 判定对账（画 / 不画 / 缺判定 / 越界 / 重复）
 *   · 同指合并（merge_into 并块、目标不存在时自己成块）
 */
import { parseEntries, renderEntries, assembleVisual } from '../src/core/visual.js'

let bad = 0
function t(name, cond) {
    if (!cond) bad++
    console.log(`${cond ? 'PASS' : 'FAIL'}  ${name}`)
}

const note = '天空：云被染黑了。\n  太阳碎进了黑色里。\n光线：出海口的方向也黑了。\n'

// ─── 解析 ───
const entries = parseEntries(note)
t('解析出两条词条', entries.length === 2)
t('缩进续行归上一条', entries[0].lines.length === 2)
t('首行带「词：」', entries[0].lines[0].startsWith('天空：'))
t('无主续行被丢弃', parseEntries('  孤行。\n天空：云。\n')[0].term === '天空')

// ─── 组装：逐字 ───
t('组装与输入一字不差', renderEntries(entries) === note)

// ─── 判定对账 ───
const verdicts = [
    { term: '天空', 画: true },
    { term: '光线', 画: false, why: '光属性' },
]
const r = assembleVisual(entries, verdicts)
t('只留画词', r.entries.length === 1 && r.entries[0].term === '天空')
t('不画词带理由', r.skipped.length === 1 && r.skipped[0].term === '光线' && r.skipped[0].why === '光属性')
t('缺判定报出来', assembleVisual(entries, [{ term: '天空', 画: true }]).missing.join() === '光线')

const extra = assembleVisual(entries, [...verdicts, { term: '红烧肉', 画: true }])
t('越界判定报出来', extra.unknown.join() === '红烧肉')

const dup = assembleVisual(entries, [...verdicts, { term: '光线', 画: true }])
t('重复判定只取第一个', dup.duplicated.join() === '光线' && dup.entries.length === 1)

t('空白不影响对账', assembleVisual([{ term: '天空', lines: ['天空：云。'] }], [{ term: ' 天空 ', 画: true }]).entries.length === 1)

// ─── 同指合并 ───
const MERGED = '金鱼：一条鱼。\n尾巴：鱼的尾巴。\n黑色：那团黑。\n'
const mEntries = parseEntries(MERGED)
const mr = assembleVisual(mEntries, [
    { term: '金鱼', 画: true },
    { term: '尾巴', 画: true, merge_into: '金鱼' },
    { term: '黑色', 画: true, merge_into: '金鱼' },
])
t('同指合并成一个块', mr.entries.length === 1 && mr.entries[0].term === '金鱼')
t('被合并的句子挂到块后', mr.entries[0].lines.length === 3)
t('合并清单报出来', mr.merged.map(m => `${m.term}→${m.into}`).join() === '尾巴→金鱼,黑色→金鱼')

const noTarget = assembleVisual(parseEntries('甲：甲句。\n乙：乙句。\n'), [
    { term: '甲', 画: true },
    { term: '乙', 画: true, merge_into: '丙' },
])
t('合并目标不存在就自己成块', noTarget.entries.length === 2 && noTarget.merged.length === 0)

console.log(bad ? `\n${bad} 项未通过` : '\n全部通过')
process.exit(bad ? 1 : 0)
