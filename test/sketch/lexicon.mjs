import { parseLayout, validateLayout, renderLayout, VOCAB, systemFor } from '../../src/sketch/lexicon.js'
import { noteTerms } from '../../src/core/text.js'

let failed = 0
const eq = (name, got, want) => {
    const okk = JSON.stringify(got) === JSON.stringify(want)
    if (!okk) failed++
    console.log(`${okk ? 'PASS' : 'FAIL'}  ${name}`)
    if (!okk) console.log(`      got = ${JSON.stringify(got)}\n      want= ${JSON.stringify(want)}`)
}
const ok = (name, cond, detail) => {
    if (!cond) failed++
    console.log(`${cond ? 'PASS' : 'FAIL'}  ${name}${cond || !detail ? '' : '  -> ' + detail}`)
}

// 真实形态的注释表
const note = `河面：河水一节一节地变暗，从清绿到灰暗到纯黑。
  河面黑了。
金鱼：只有那条金鱼还在那里，悬在黑色的正中央。
  它就在浅水处，黑色的，鳞片在某种不知来源的光线下泛着油润的光泽。
鱼尾：但当我再看了一眼它的尾巴——
  像一团被风吹乱的墨，像冬天呵出的白雾，像焚烧后升腾的黑烟。
天空：天空从边缘开始变黑，黑色一寸一寸地向中心合拢。
`

// ── 1. 词提取 ──
eq('noteTerms 只取顶格条目', noteTerms(note), ['河面', '金鱼', '鱼尾', '天空'])

// ── 2. 解析 ──
const modelOut = `
河面 {
  是什么: 铺满;
  位置: 下方;
  颜色: 很黑;
  层: 1;
  源: 河水一节一节地变暗，从清绿到灰暗到纯黑。
}

金鱼 {
  是什么: 块;
  里面: 鱼尾;
  位置: 正中;
  大小: 中等;
  颜色: 很黑;
  层: 3;
  源: 只有那条金鱼还在那里，悬在黑色的正中央。
}

鱼尾 {
  是什么: 块;
  位置: 金鱼的右边;
  大小: 大;
  颜色: 纯黑;
  边: 散开;
  层: 4;
  源: 像一团被风吹乱的墨，像冬天呵出的白雾，像焚烧后升腾的黑烟。
}
`
const blocks = parseLayout(modelOut)
eq('解析出 3 块', blocks.length, 3)
eq('块名正确', blocks.map(b => b.name), ['河面', '金鱼', '鱼尾'])
eq('字段解析', blocks[1].fields['大小'], '中等')

const v1 = validateLayout(blocks, note)
eq('三块全留下', v1.blocks.map(b => b.name), ['河面', '金鱼', '鱼尾'])
eq('没有丢弃', v1.dropped, [])
eq('父子成立', v1.blocks[2].parent, '金鱼')

// ── 3. 单行块也能解析 ──
const inline = parseLayout('光 { 是什么: 铺满; 颜色: 亮; 源: 天空从边缘开始变黑，黑色一寸一寸地向中心合拢。 }')
eq('单行块解析出 1 块', inline.length, 1)
eq('单行块字段齐全', Object.keys(inline[0].fields).sort(), ['是什么', '源', '颜色'].sort())

// ── 4. 丢弃：源编造 ──
const fake = parseLayout('雾 { 是什么: 铺满; 源: 雾从水底升起来了。 }')
const v2 = validateLayout(fake, note)
eq('编造的原句被丢', v2.blocks, [])
ok('原因说明是源对不上', /源 对不上/.test(v2.dropped[0]?.why ?? ''), v2.dropped[0]?.why)

// ── 5. 丢弃：没有源 ──
const noSrc = parseLayout('光 { 是什么: 铺满; 颜色: 亮; }')
const v3 = validateLayout(noSrc, note)
eq('没写源被丢', v3.blocks, [])
eq('原因是没源', v3.dropped[0].why, '没有 源')

// ── 6. 字段不在词表 → 丢字段不丢块 ──
const badField = parseLayout('金鱼 { 是什么: 块; 颜色: 深蓝; 源: 它就在浅水处，黑色的，鳞片在某种不知来源的光线下泛着油润的光泽。 }')
const v4 = validateLayout(badField, note)
eq('块保留', v4.blocks.length, 1)
eq('坏字段被删', v4.blocks[0].fields['颜色'], undefined)
ok('警告说明字段被忽略', /不在词表/.test(v4.warnings[0] ?? ''), v4.warnings[0])

// ── 7. 单边认亲 → 丢 ──
const oneSided = parseLayout('鱼尾 { 是什么: 块; 位置: 金鱼的右边; 源: 像一团被风吹乱的墨，像冬天呵出的白雾，像焚烧后升腾的黑烟。 }')
const v5 = validateLayout(oneSided, note)
eq('父块不存在，子被丢', v5.blocks, [])
ok('原因提到不是已知块', /不是已知的块/.test(v5.dropped[0]?.why ?? ''), v5.dropped[0]?.why)

// ── 8. 成环 → 全丢（互相当父，没有根）──
const cyc = parseLayout(`
甲 { 是什么: 块; 里面: 乙; 位置: 乙的右边; 源: 河水一节一节地变暗，从清绿到灰暗到纯黑。 }
乙 { 是什么: 块; 里面: 甲; 位置: 甲的右边; 源: 河面黑了。 }
`)
const v6 = validateLayout(cyc, note)
eq('成环全部丢弃', v6.blocks, [])
ok('原因提到成环', v6.dropped.some(d => /成环/.test(d.why)), JSON.stringify(v6.dropped))

// ── 9. 渲染回文本 ──
const text = renderLayout(v1.blocks)
ok('渲染含块名', text.includes('金鱼 {'), text.slice(0, 60))
ok('渲染字段带分号', text.includes('  位置: 正中;'))
ok('可再解析回来', parseLayout(text).length === 3)

// ── 10. 词表 ──
ok('词表字段齐全', ['是什么', '大小', '颜色', '边', '位置'].every(f => VOCAB[f]), Object.keys(VOCAB).join(', '))

// ── 11. 提示词与词表同源 ──
const sys = systemFor()
const allWords = Object.values(VOCAB).flat()
const lost = allWords.filter(w => !sys.includes(w))
eq('提示词里包含全部词表词', lost, [])
ok('提示词不给模型写数字的机会', /不写数字/.test(sys) && /不写百分比/.test(sys))
ok('提示词判据是边界，不是题材举例', /能指出边界/.test(sys) && !/水面|地面|动物/.test(sys))
ok('提示词要求包含关系双向声明', /里面/.test(sys) && /的<方向>/.test(sys))

// 扩词表后提示词自动跟上（模拟：临时塞一个词）
VOCAB.位置.push('边角')
ok('扩词表后提示词自动包含新词', systemFor().includes('边角'))
VOCAB.位置.pop()
ok('撤回后提示词也不含它', !systemFor().includes('边角'))

console.log(failed ? `\n${failed} 项未通过` : '\n全部通过')
process.exit(failed ? 1 : 0)
