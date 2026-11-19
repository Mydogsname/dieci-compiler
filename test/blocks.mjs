/**
 * 块解析与拼 HTML 的测试：core/blocks.js 是「坏了不会报错、只会排错」的地方。
 *
 * 覆盖：
 *   · 解析（嵌套、百分比、画布）
 *   · 脏数据（缺词 / 坐标不是数 / 宽高非正 / 越出父块 / 套太深 / 超块数）
 *   · 截断抢救
 *   · 拼装（嵌套 div、百分比、白底黑框、标签转义、不出现颜色）
 */
import {
    MAX_DEPTH, BLOCKS_MAX, parseBlocks, toHtml, listBlocks, blockTerms, repeatedTerms,
} from '../src/core/blocks.js'

let bad = 0
function t(name, cond) {
    if (!cond) bad++
    console.log(`${cond ? 'PASS' : 'FAIL'}  ${name}`)
}

const wrap = blocks => JSON.stringify({ 画布: [900, 640], 块: blocks })
const throws = fn => { try { fn(); return false } catch { return true } }

// ─── 解析 ───
const basic = parseBlocks(wrap([
    { 词: '河面', x: 0, y: 45, w: 100, h: 55, 内: [{ 词: '金鱼', x: 30, y: 30, w: 40, h: 30 }] },
    { 词: '天空', x: 0, y: 0, w: 100, h: 45 },
]))
t('解析出块', basic.blocks.length === 2)
t('嵌套进 inner', basic.blocks[0].inner[0].term === '金鱼')
t('块数含嵌套', basic.count === 3)
t('层数算对', basic.depth === 2)
t('保留画布', basic.viewBox.join(' ') === '900 640')
t('没有丢弃', basic.dropped.length === 0)

const fenced = parseBlocks('好的：\n```json\n' + wrap([{ 词: '甲', x: 0, y: 0, w: 10, h: 10 }]) + '\n```\n以上')
t('围栏加废话也能读', fenced.blocks.length === 1)

t('空输出报错', throws(() => parseBlocks('   ')))
t('没有块数组报错', throws(() => parseBlocks('{"画布":[900,640]}')))
t('画布残缺时用默认', parseBlocks('{"块":[{"词":"甲","x":0,"y":0,"w":10,"h":10}]}').viewBox.join(' ') === '900 640')

// ─── 脏数据 ───
const dirty = parseBlocks(wrap([
    { 词: '甲', x: 0, y: 0, w: 20, h: 20 },
    { x: 0, y: 0, w: 20, h: 20 },
    { 词: '丙', x: '左', y: 0, w: 20, h: 20 },
    { 词: '丁', x: 0, y: 0, w: 0, h: 20 },
    { 词: '戊', x: 90, y: 0, w: 50, h: 20 },   // 越出父块：钳到 10
]))
t('只留下合格的', dirty.blocks.length === 2)
t('丢弃 3 个', dirty.dropped.length === 3)
t('丢弃写明第几项和原因', dirty.dropped.every(d => d.index >= 1 && d.why))
t('越出父块被钳住', dirty.blocks[1].w === 10)

const deep = parseBlocks(wrap([
    { 词: '一', x: 0, y: 0, w: 100, h: 100, 内: [
        { 词: '二', x: 0, y: 0, w: 80, h: 80, 内: [
            { 词: '三', x: 0, y: 0, w: 60, h: 60, 内: [
                { 词: '四', x: 0, y: 0, w: 40, h: 40 },
            ] },
        ] },
    ] },
]))
t(`最多 ${MAX_DEPTH} 层`, deep.depth === MAX_DEPTH)
t('超出的那层报了出来', deep.notes.some(n => n.includes('层')))

const many = parseBlocks(wrap(Array.from({ length: BLOCKS_MAX + 5 }, (_, i) => ({ 词: `词${i}`, x: 0, y: 0, w: 10, h: 10 }))))
t(`块数不超过 ${BLOCKS_MAX}`, many.blocks.length === BLOCKS_MAX)
t('超出的块报上限', many.dropped.some(d => d.why.includes('上限')))

// ─── 截断抢救 ───
const cut = '{"画布":[900,640],"块":[{"词":"甲","x":0,"y":0,"w":20,"h":20},{"词":"乙","x":0,"y":0,"w":10'
const rescued = parseBlocks(cut)
t('截断后保住写完整的块', rescued.blocks.length === 1 && rescued.repaired === true)
t('一块都没写完整就报错', throws(() => parseBlocks('{"画布":[900,640],"块":[{"词":"甲"')))

// ─── 拼装 ───
const html = toHtml(basic)
t('输出嵌套 div', (html.match(/<div class="块"/gu) ?? []).length === 3)
t('用百分比定位', html.includes('left:30%') && html.includes('width:40%'))
t('每块标着词', html.includes('<span class="签">金鱼</span>'))
t('画布按 viewBox 出比例', html.includes('aspect-ratio:900/640'))

const tricky = toHtml(parseBlocks(wrap([{ 词: '<b>&', x: 0, y: 0, w: 10, h: 10 }])))
t('词里的尖括号被转义', tricky.includes('&lt;b&gt;&amp;') && !tricky.includes('<b>'))
const markup = tricky.split('\n').filter(l => l.includes('class="块"')).join('')
t('块上没有颜色字段', !/color|fill|background/iu.test(markup))

// ─── 清单与统计 ───
t('清单按层缩进', listBlocks(basic.blocks).length === 3 && listBlocks(basic.blocks)[1].startsWith('　'))
t('词去重保序', blockTerms(basic.blocks).join('/') === '河面/金鱼/天空')
t('重复词被数出来', repeatedTerms(parseBlocks(wrap([
    { 词: '甲', x: 0, y: 0, w: 10, h: 10 },
    { 词: '甲', x: 20, y: 0, w: 10, h: 10 },
])).blocks).join() === '甲×2')

console.log(bad ? `\n${bad} 项未通过` : '\n全部通过')
process.exit(bad ? 1 : 0)
