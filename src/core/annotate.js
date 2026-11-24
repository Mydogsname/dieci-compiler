/**
 * 注释表的渲染：一个词一条，首句跟在「词：」后，其余句子两空格缩进作续行。
 *
 * dieci 与 supplement 的产物同构，渲染逻辑原来各写一份、逐字相同；集中到这里，
 * 改一处即两处生效。不写标题、不写统计、不写来源——这个文件只表达
 * 「哪些句子属于同一个词」。
 *
 * 纯函数，不碰 fs、不调模型。
 */

/**
 * @param {Array<{ term: string, matches: Array<{ sentence: string }> }>} entries
 * @returns {string} 注释表文本；没有条目时返回空串
 */
export function renderAnnotation(entries) {
    const lines = []
    for (const e of entries) {
        e.matches.forEach((m, i) => {
            lines.push(i === 0 ? `${e.term}：${m.sentence}` : `  ${m.sentence}`)
        })
    }
    return lines.length ? lines.join('\n') + '\n' : ''
}
