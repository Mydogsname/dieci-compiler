/**
 * 文本判据的测试：core/text.js 是整条链的确定性部分，改坏了不会报错，只会悄悄放行。
 *
 * 覆盖四类：
 *   · 切句与语义文件格式（splitSentences / parseSemantic / renderSemantic）
 *   · 对账（checkNotes：保真 / 覆盖 / 结构）
 *   · 取词与命名（noteTerms / themeFileName）
 *   · 出成品前后的核对（uncoveredSpans / unsourcedConstraints）
 */
import {
    splitSentences, parseSemantic, renderSemantic, toGroups, checkNotes,
    noteTerms, themeFileName, uncoveredSpans, unsourcedConstraints,
} from '../src/core/text.js'
import { parseModelJson } from '../src/core/json.js'

let bad = 0
function t(name, cond) {
    if (!cond) bad++
    console.log(`${cond ? 'PASS' : 'FAIL'}  ${name}`)
}

// ─── 切句 ───
t('按 。！？； 切', splitSentences('甲。乙！丙？丁；').length === 4)
t('硬换行也切', splitSentences('甲。\n乙').length === 2)
t('压掉首尾空白', splitSentences('  甲。  ')[0] === '甲。')

// ─── 语义文件格式 ───
t('围栏被剥掉', JSON.stringify(parseSemantic('```\n甲。\n\n乙。\n```')) === JSON.stringify(['甲。', '', '乙。']))
t('组间只留一个空行', renderSemantic(['甲。', '', '', '乙。']) === '甲。\n\n乙。\n')
t('空行即组界', toGroups(['甲。', '', '乙。']).length === 2)

// ─── 对账 ───
const body = '甲。乙。'
const good = checkNotes(body, '甲。\n乙。\n')
t('完全一致判通过', good.ok && good.sentenceCount === 2 && good.noteCount === 2)
t('改一个字被抓', !checkNotes(body, '甲。\n丙。\n').ok)
t('漏一句进 missing', checkNotes(body, '甲。\n').missing.length === 1)
t('一行两句被指出来', checkNotes(body, '甲。乙。\n').problems.some(p => p.includes('2 句')))
t('连续空行被指出来', checkNotes(body, '甲。\n\n\n乙。\n').problems.some(p => p.includes('连续空行')))
t('重复行被指出来', checkNotes('甲。甲。', '甲。\n甲。\n').problems.some(p => p.includes('重复行')))

// ─── 取词与命名 ───
const note = '金鱼：然后我看见了那条金鱼。\n  它就在浅水处。\n光线：出海口的方向也黑了。\n'
t('只认顶格条目', JSON.stringify(noteTerms(note)) === JSON.stringify(['金鱼', '光线']))
t('单字词也成词', JSON.stringify(noteTerms('岸：或者岸已经没了。\n')) === JSON.stringify(['岸']))
t('主题转文件名', themeFileName('黑色金鱼/生图') === '黑色金鱼_生图')
t('主题全空时兜底', themeFileName('   ') === '指定主题')

// ─── 主题核对：逐成分，不只看「含一个词」 ───
t('主题就是词本身 → 无表外成分', uncoveredSpans('金鱼', ['金鱼'], '金鱼').length === 0)
t('主题多出的名词被报出来', JSON.stringify(uncoveredSpans('金鱼红烧肉', ['金鱼'], '金鱼')) === JSON.stringify(['红烧肉']))
t('表外成分在原料里出现过就放行', uncoveredSpans('金鱼红烧肉', ['金鱼'], '金鱼 红烧肉').length === 0)

// ─── 正文核对：捏造的否定约束 ───
t('原料里有的否定约束不报', unsourcedConstraints('不要模糊。', '不要模糊').length === 0)
t('捏造的否定约束被报出来', JSON.stringify(unsourcedConstraints('不要人物。不要模糊。', '不要模糊')) === JSON.stringify(['不要人物']))

// ─── 模型输出的 JSON：外面裹人话也要能读 ───
const take = v => (Array.isArray(v.matches) ? v : (() => { throw new Error('matches 不是数组') })())
t('裸 JSON 直接读', parseModelJson('{"matches":[1,3]}', take).matches.length === 2)
t('围栏加废话也能读', parseModelJson('好的，如下：\n```json\n{"matches":[2]}\n```\n以上。', take).matches.length === 1)
t('没有 JSON 就报错', (() => { try { parseModelJson('我拒绝输出', take); return false } catch (e) { return e.message.includes('未返回 JSON') } })())
t('结构不合格报原文', (() => { try { parseModelJson('{"x":1}', take); return false } catch (e) { return e.message.includes('不合格') } })())

console.log(bad ? `\n${bad} 项未通过` : '\n全部通过')
process.exit(bad ? 1 : 0)