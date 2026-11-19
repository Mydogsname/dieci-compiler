/**
 * 宿主契约检查：我们 import 的每一个宿主导出，必须真的存在。
 *
 * 为什么要有这个：一次把 `CallId` 误写成 `ToolCallId`，
 * `node --check` 通过、单元测试通过（它们都不 import 宿主），
 * 直到重启宿主才炸——而炸的是整棵插件树，所有工具一起不可用。
 * 这个脚本直接 import 宿主的 lib 逐个核对，一条命令就能发现。
 *
 * 找不到宿主安装时跳过，不当失败。
 */
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { dirname, join, resolve } from 'node:path'

const HERE = dirname(fileURLToPath(import.meta.url))
const SRC = resolve(HERE, '..', 'src')

/** 宿主包的几种可能落点（按顺序试） */
const CANDIDATES = [
    process.env.DSH_AI_MODULES,
    'C:/Users/a/.dsh/profiles/node_modules/@deepseek-ai',
].filter(Boolean)

const base = CANDIDATES.find(p => existsSync(join(p, 'dsh-llm', 'lib/index.js')))
if (!base) {
    console.log('SKIP  找不到宿主安装（@deepseek-ai/*），跳过契约检查')
    console.log('      可用 DSH_AI_MODULES 环境变量指定目录')
    process.exit(0)
}
console.log(`宿主位置：${base}`)

function walk(dir, out = []) {
    for (const e of readdirSync(dir, { withFileTypes: true })) {
        const p = join(dir, e.name)
        if (e.isDirectory()) walk(p, out)
        else if (e.name.endsWith('.js')) out.push(p)
    }
    return out
}

// ── 收集源码里所有宿主 import ──
const wanted = new Map()
for (const file of walk(SRC)) {
    const text = readFileSync(file, 'utf-8')
    for (const m of text.matchAll(/import\s+\{([^}]*)\}\s+from\s+['"]@deepseek-ai\/([^'"]+)['"]/gu)) {
        const pkg = m[2]
        if (!wanted.has(pkg)) wanted.set(pkg, new Set())
        for (const part of m[1].split(',')) {
            const n = part.trim().split(/\s+as\s+/u).pop().trim()
            if (n) wanted.get(pkg).add(n)
        }
    }
}

// ── 对照宿主实际导出 ──
let bad = 0
for (const [pkg, set] of [...wanted].sort()) {
    const names = [...set].sort()
    const entry = join(base, pkg, 'lib/index.js')
    let mod
    try {
        mod = await import(pathToFileURL(entry).href)
    } catch (err) {
        console.log(`LOAD FAIL  ${pkg}：${err.message}`)
        bad++
        continue
    }
    for (const n of names) {
        const present = n in mod
        if (!present) bad++
        console.log(`${present ? 'OK   ' : 'MISS '}  ${pkg} . ${n}`)
    }
}

console.log(bad ? `\n${bad} 个宿主导出不存在` : '\n宿主契约全部满足')
process.exit(bad ? 1 : 0)
