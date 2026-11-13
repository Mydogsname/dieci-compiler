import fs from 'node:fs/promises'
import path from 'node:path'
import { OUT_DIR, PLAIN_SUFFIX, REMAIN_SUFFIX } from './paths.js'
import { workspaceName } from './text.js'

/**
 * 读原料：注释表在哪、剩余文本在哪、各有几层。
 *
 * compose 与 layout 共用同一套规则，避免「同一逻辑两个副本」——
 * 上次抽公共模块就是为了这个。
 */

/**
 * 扫 <工作区>/叠词/ 下的注释表，按叠层顺序返回：
 *   先 <工作区名>-注释.txt（dieci 的无题划分：管内容），
 *   再其余 <题目>-注释.txt（supplement 的有题划分：补规格与约束），按文件名排序。
 * @param {string} root 工作区绝对路径
 * @returns {Promise<string[]>} 绝对路径
 */
export async function scanNotes(root) {
    const dir = path.join(root, OUT_DIR)
    const names = (await fs.readdir(dir).catch(() => []))
        .filter(n => n.endsWith(PLAIN_SUFFIX))

    const primary = `${workspaceName(root)}${PLAIN_SUFFIX}`
    const head = names.filter(n => n === primary)
    const rest = names.filter(n => n !== primary).sort()
    return [...head, ...rest].map(n => path.join(dir, n))
}

/**
 * 剩余文本的缺省路径：<工作区>\<工作区名>-剩余.txt
 * @param {string} root
 * @returns {string}
 */
export function residualPathFor(root) {
    return path.join(root, `${workspaceName(root)}${REMAIN_SUFFIX}`)
}
