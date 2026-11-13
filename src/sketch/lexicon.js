/**
 * 画面注释文件的词表与校验。
 *
 * 注释文件是语义的「空间投影」，和注释表同级：
 *
 *   河面 {
 *     是什么: 铺满;
 *     位置: 下方;
 *     颜色: 很黑;
 *     层: 1;
 *     源: 河水一节一节地变暗，从清绿到灰暗到纯黑;
 *   }
 *
 * 本文件只做三件事：解析文本、查词表、八条校验。
 * 不碰 fs、不调模型、不碰浏览器——输入一段文本，输出一份结构，便于单测。
 */

/**
 * 字段 → 允许的词。模型只能从这里挑，写别的会被丢掉。
 * 这里是**唯一一份**词表：layout 的系统提示也从它拼，改一处即全局生效。
 */
export const VOCAB = {
    是什么: ['块', '铺满', '线', '点'],
    大小: ['一点', '小', '中等', '大', '巨大', '占半', '占满'],
    颜色: ['很黑', '纯黑', '暗', '半透', '淡', '亮', '白'],
    边: ['椭圆', '方', '散开', '柔和', '硬'],
    位置: ['正中', '上方', '下方', '左边', '右边', '远处', '近处'],
}

/** 「<父块>的<方向>」里允许的方向 */
export const DIRECTION = ['正中', '上方', '下方', '左边', '右边', '里面', '外面']

/** 一块能写的字段，同时是落盘时的输出顺序 */
export const FIELDS = ['是什么', '里面', '位置', '大小', '颜色', '边', '层', '源']

/**
 * 系统提示。词表从 VOCAB 拼出来，不在别处另抄一份——
 * 提示词和校验必须同源，否则扩词表时容易改一处漏一处（模型按提示写、校验按词表拒）。
 *
 * 判断依据写「能不能指出边界」，不写题材举例：举例会把模型往那几个词上带，
 * 上次「天空」就因为被举成实体，写成了铺满。
 * @returns {string}
 */
export function systemFor() {
    const list = f => VOCAB[f].join(' / ')
    return `你是画面结构器。用户给你一张注释表：一行一个词，词后面是原句，两空格缩进的续行属于同一个词。

你的任务：为每个**能指出边界**的词写一块「画面注释」，说明它在画面上是什么、在哪、多大、什么颜色。

画不画：
- 能指出它的边界在哪的，写块。
- 说不清边界、只能形容感觉的，不要写块——它们交给提示词，不进这里。

是什么怎么选：
- 一件有轮廓的东西 → 块
- 铺满整个画面的底 → 铺满
- 细长条 → 线
- 很小的点 → 点

格式（逐条照做）：
1. 每个能画的词一块，块名就用那个词：
   词 {
     是什么: …;
     里面: 子块名;
     位置: …;
     大小: …;
     颜色: …;
     边: …;
     层: 3;
     源: 原句;
   }
2. 除了 源 和 层，其余字段拿不准就不写，不要猜、不要凑。
3. 字段值只能从下面这些词里挑，写别的会被丢弃：
   是什么 —— ${list('是什么')}
   位置   —— ${list('位置')}；或「<父块名>的<方向>」
   大小   —— ${list('大小')}
   颜色   —— ${list('颜色')}
   边     —— ${list('边')}
4. 包含关系要两边都写：
   某个词如果是另一个词的部位或组成部分，
   子块的 位置 写成「<父块>的<方向>」，同时父块的 里面 列出这个子块。
   判断不了就不写，不要硬套。
5. 源 要挑**最能说明这块长什么样**的那一句，原样照抄；
   别选只交代顺序的过渡句（「然后…」「接着…」这种）。
6. 层：铺满的写 1~2，实体的写 3~5，笼罩全局的写 9。
7. 绝对不写数字、不写百分比、不写 px；「层」例外，必须写整数。
8. 不写解释、不包代码块，只输出块本身。`
}

/** 一次最多几块：多了人看不完，编译也失控 */
const MAX_BLOCKS = 32

/** 比对前去掉标点与空白，只留字 */
const NOISE = /[\s。，、；：！？…—－·“”‘’（）《》〈〉「」『』【】,.．;:!?()"'\-]/gu
const plain = s => String(s ?? '').replace(NOISE, '')

/**
 * 解析注释文件文本 → 块数组。
 * 容忍代码块围栏、注释、缺分号。
 * @param {string} text 模型输出的注释文件
 * @returns {Array<{ name: string, fields: Record<string, string> }>}
 */
export function parseLayout(text) {
    const lines = String(text ?? '')
        .replace(/\r\n?/gu, '\n')
        .replace(/\/\*[\s\S]*?\*\//gu, '')
        .split('\n')
        .map(l => l.trim())
        .filter(l => l && !/^```/u.test(l) && !l.startsWith('//'))

    const blocks = []
    let cur = null

    for (const line of lines) {
        // 单行块：名 { 字段: 值; 字段: 值; }
        const inline = /^(.+?)\s*\{([^{}]*)\}\s*;?\s*$/u.exec(line)
        if (inline) {
            const blk = { name: inline[1].trim(), fields: {} }
            for (const part of inline[2].split(/[;；]/u)) {
                const pair = /^([^:：]+)[:：]\s*(.*?)\s*$/u.exec(part.trim())
                if (!pair) continue
                const k = pair[1].trim()
                const val = pair[2].trim()
                if (FIELDS.includes(k) && val) blk.fields[k] = val
            }
            if (blk.name) blocks.push(blk)
            continue
        }

        const open = /^(.+?)\s*\{\s*$/u.exec(line)
        if (open) {
            cur = { name: open[1].trim(), fields: {} }
            blocks.push(cur)
            continue
        }
        if (/^\}\s*;?\s*$/u.test(line)) {
            cur = null
            continue
        }

        const pair = /^([^:：]+)[:：]\s*(.*?)\s*;?\s*$/u.exec(line)
        if (!pair || !cur) continue
        const key = pair[1].trim()
        const value = pair[2].trim()
        if (FIELDS.includes(key) && value) cur.fields[key] = value
    }

    return blocks.filter(b => b.name && !b.name.includes(' '))
}

/** 父块的 `里面` 是否列出了这个子块 */
function listsChild(parent, name) {
    const inner = parent.fields.里面
    if (!inner) return false
    return inner.split(/[\s,，、]+/u).filter(Boolean).includes(name)
}

/**
 * 八条校验。不合格的块直接丢，丢的原因要报给人。
 *
 * 1. 每块必须写 `源`
 * 2. `源` 必须能在注释表里找到原句（防编造）
 * 3. `是什么` 必须在词表
 * 4. 其它字段的值必须在词表；不在就丢这个字段，不丢整块
 * 5. `位置` 写成「X的Y」，X 必须是已知块
 * 6. 父块的 `里面` 必须列了它（父子要双向声明，防单边认亲）
 * 7. 父子关系不能成环
 * 8. 最多 32 块
 *
 * @param {ReturnType<typeof parseLayout>} blocks
 * @param {string} noteText 注释表全文
 * @returns {{ blocks: any[], dropped: Array<{name: string, why: string}>, warnings: string[] }}
 */
export function validateLayout(blocks, noteText) {
    const dropped = []
    const warnings = []
    const note = plain(noteText)

    // ── 1~3：出处与分类 ──
    const kept = []
    for (const b of blocks) {
        const src = b.fields.源
        if (!src) {
            dropped.push({ name: b.name, why: '没有 源' })
            continue
        }
        const s = plain(src)
        if (s.length < 4 || !note.includes(s)) {
            dropped.push({ name: b.name, why: `源 对不上注释表原句：${src}` })
            continue
        }
        const kind = b.fields.是什么 || '块'
        if (!VOCAB.是什么.includes(kind)) {
            dropped.push({ name: b.name, why: `是什么「${kind}」不在词表` })
            continue
        }
        b.kind = kind
        kept.push(b)
    }

    // ── 4：字段值 ──
    for (const b of kept) {
        for (const f of ['大小', '颜色', '边']) {
            const v = b.fields[f]
            if (v === undefined) continue
            if (!VOCAB[f].includes(v)) {
                delete b.fields[f]
                warnings.push(`${b.name}.${f}「${v}」不在词表，已忽略`)
            }
        }

        const pos = b.fields.位置
        if (pos !== undefined && !VOCAB.位置.includes(pos) && !/^(.+?)的(.+)$/u.test(pos)) {
            delete b.fields.位置
            warnings.push(`${b.name}.位置「${pos}」不在词表，已忽略`)
        }

        const layer = b.fields.层
        if (layer !== undefined && !/^\d+$/u.test(layer)) {
            delete b.fields.层
            warnings.push(`${b.name}.层「${layer}」不是整数，已忽略`)
        }
    }

    // ── 5、6：父子要双向声明 ──
    const byName = new Map()
    for (const b of kept) byName.set(b.name, b)

    let final = []
    for (const b of kept) {
        const pos = b.fields.位置
        const m = pos ? /^(.+?)的(.+)$/u.exec(pos) : null
        if (m) {
            const parentName = m[1].trim()
            const dir = m[2].trim()
            const parent = byName.get(parentName)
            if (!parent) {
                dropped.push({ name: b.name, why: `位置写了「${pos}」，但「${parentName}」不是已知的块` })
                continue
            }
            if (!DIRECTION.includes(dir)) {
                dropped.push({ name: b.name, why: `位置里的方向「${dir}」不认识` })
                continue
            }
            if (!listsChild(parent, b.name)) {
                dropped.push({ name: b.name, why: `「${parentName}」的 里面 没有列出「${b.name}」` })
                continue
            }
            b.parent = parentName
            b.dir = dir
        }
        final.push(b)
    }

    // ── 7：防环 ──
    const rooted = final.filter(b => !b.parent)
    const reachable = new Set()
    const mark = (b) => {
        if (reachable.has(b.name)) return
        reachable.add(b.name)
        for (const c of final) if (c.parent === b.name) mark(c)
    }
    for (const b of rooted) mark(b)
    final = final.filter(b => {
        if (reachable.has(b.name)) return true
        dropped.push({ name: b.name, why: '父子关系成环，或挂在一个被丢掉的块下' })
        return false
    })

    // ── 8：数量上限 ──
    if (final.length > MAX_BLOCKS) {
        const sorted = [...final].sort((a, b) => Number(a.fields.层 ?? 99) - Number(b.fields.层 ?? 99))
        for (const b of sorted.slice(MAX_BLOCKS)) {
            dropped.push({ name: b.name, why: `超过 ${MAX_BLOCKS} 块上限` })
        }
        final = sorted.slice(0, MAX_BLOCKS)
    }

    return { blocks: final, dropped, warnings }
}

/**
 * 块数组 → 注释文件文本。字段按固定顺序输出，方便人读与 diff。
 * @param {any[]} blocks
 * @returns {string}
 */
export function renderLayout(blocks) {
    const out = []
    for (const b of blocks) {
        out.push(`${b.name} {`)
        for (const f of FIELDS) {
            const v = b.fields[f]
            if (v === undefined || v === '') continue
            out.push(`  ${f}: ${v};`)
        }
        out.push('}')
        out.push('')
    }
    return out.length ? out.join('\n').trimEnd() + '\n' : ''
}
