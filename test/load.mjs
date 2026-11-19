/**
 * 加载检查：用真宿主的 defineTool 把插件 apply 一遍，确认六个工具都注册成功。
 *
 * 为什么要有这个：
 *   host-imports.mjs 只管「导出的名字在不在」，
 *   管不到「schema 写错 / apply 里抛异常 / 忘了 register」。
 *   这一类错误同样会让整棵插件树加载失败，而且只有重启宿主才暴露。
 *
 * 做法：用 module.register 挂一个解析钩子，把 @deepseek-ai/* 指到本地装的宿主，
 * 这样 src/ 里的裸导入不用 node_modules 也能解析。
 *
 * 找不到宿主安装时跳过，不当失败。
 */
import { register } from 'node:module'
import { existsSync } from 'node:fs'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { dirname, join, resolve } from 'node:path'

const HERE = dirname(fileURLToPath(import.meta.url))
const SRC = resolve(HERE, '..', 'src')

const CANDIDATES = [
    process.env.DSH_AI_MODULES,
    'C:/Users/a/.dsh/profiles/node_modules/@deepseek-ai',
].filter(Boolean)

const base = CANDIDATES.find(p => existsSync(join(p, 'dsh-llm', 'lib/index.js')))
if (!base) {
    console.log('SKIP  找不到宿主安装（@deepseek-ai/*），跳过加载检查')
    console.log('      可用 DSH_AI_MODULES 环境变量指定目录')
    process.exit(0)
}

// ── 解析钩子：把 @deepseek-ai/* 交给宿主自己的 node_modules 去解析 ──
// 做法是把 parentURL 换成一个落在宿主 node_modules 里的锚点，再交回默认解析器，
// 这样 exports 映射、子路径、依赖链全都按宿主真实规则走，不靠我们猜路径。
const anchor = pathToFileURL(join(dirname(base), '__dsh_anchor__.js')).href
const hook = `
const ANCHOR = ${JSON.stringify(anchor)}
export async function resolve(spec, context, next) {
    if (spec.startsWith('@deepseek-ai/')) {
        return next(spec, { ...context, parentURL: ANCHOR })
    }
    return next(spec, context)
}
`
register(`data:text/javascript,${encodeURIComponent(hook)}`)

// ── 假 ctx：只记录注册结果 ──
const tools = []
const commands = []
const sections = []
const ctx = {
    tools: { register: (def) => { tools.push(def); return () => {} } },
    commands: { register: (def) => { commands.push(def); return () => {} } },
    systemPrompt: { section: (s) => { sections.push(s); return () => {} } },
    get: () => undefined,
    inject: (deps, cb) => cb(ctx),
}

let bad = 0
let mod
try {
    mod = await import(pathToFileURL(join(SRC, 'index.js')).href)
} catch (err) {
    console.log(`LOAD FAIL  src/index.js：${err.message}`)
    process.exit(1)
}

console.log(`插件名  ：${mod.name}`)
console.log(`注入    ：${JSON.stringify(mod.inject)}`)

try {
    mod.apply(ctx)
} catch (err) {
    console.log(`APPLY FAIL：${err.message}`)
    process.exit(1)
}

const WANT = ['decompose', 'check_notes', 'dieci', 'compose', 'supplement', 'render', 'visual']
const got = tools.map(t => t.name)
for (const n of WANT) {
    const has = got.includes(n)
    if (!has) bad++
    console.log(`${has ? 'OK   ' : 'MISS '}  工具 ${n}`)
}
for (const n of got.filter(g => !WANT.includes(g))) {
    console.log(`EXTRA 工具 ${n}（不在预期清单里）`)
}
console.log(`      命令 ${commands.map(c => c.name).join(' / ') || '（无）'}`)
console.log(`      提示段落 ${sections.map(s => s.name).join(' / ') || '（无）'}`)

console.log(bad ? `\n${bad} 个工具没注册上` : '\n插件加载正常')
process.exit(bad ? 1 : 0)
