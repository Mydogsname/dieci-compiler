/**
 * 模型给的 JSON：先按原样解析，不行再从第一个 { 到最后一个 } 里抠一段（容忍代码块围栏、
 * 前后废话、解释性句子）。
 *
 * 为什么单独一份：dieci 与 supplement 各有过一份同样的 try/catch/抠括号/报错，
 * 报错措辞还不一致。模型「在 JSON 外面写两句人话」是常态，这条兜底只有一套逻辑时
 * 才好维护，也只有一套口径才好排查。
 */

/**
 * @template T
 * @param {unknown} raw 模型原始输出
 * @param {(v: unknown) => T} validate 校验器：不合格就 throw，合格返回归一后的对象
 * @returns {T}
 */
export function parseModelJson(raw, validate) {
    const text = String(raw ?? '').trim()

    let first
    try {
        return validate(JSON.parse(text))
    } catch (err) {
        first = err
    }

    const start = text.indexOf('{')
    const end = text.lastIndexOf('}')
    if (start === -1 || end <= start) {
        throw new Error(`模型未返回 JSON\n原始输出：${text.slice(0, 500)}`)
    }

    try {
        return validate(JSON.parse(text.slice(start, end + 1)))
    } catch {
        throw new Error(`模型返回的 JSON 不合格：${first?.message ?? first}\n原始输出：${text.slice(0, 500)}`)
    }
}
