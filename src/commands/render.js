/**
 * /render —— 渲染支线的一键命令（骨架）。
 *
 * 顺序（代码写死，不依赖模型自觉）：
 *   visual：注释表 → 叠词\<工作区名>-画面.txt（只留画面词，句子逐字原样）
 *   render：读画面注释表 → 叠词\<工作区名>\画面.html
 *
 * 不接受参数：出画面不需要主题；与 /dieci 的「无参数」口径一致。
 * 只链 visual → render，不接 compose——compose 是与渲染平行的另一条支线。
 */

import path from 'node:path'
import { makeToolRunner } from '../core/dispatch.js'
import { OUT_DIR, workspaceRoot } from '../core/paths.js'
import { workspaceName } from '../core/text.js'

const USAGE = '用法：/render（不接受参数）'

/** 派发一次工具调用：与模型直接调用同一套策略、守卫与日志（见 core/dispatch.js） */
const runTool = makeToolRunner({ prefix: 'render-cmd' })

/**
 * 执行一次渲染链。
 * @param {object} ctx 带 tools 服务的上下文
 * @param {import('@deepseek-ai/dsh-commands').CommandInvocation} invocation
 * @returns {Promise<{ kind: 'success'|'error', text: string }>}
 */
export async function runRender(ctx, invocation) {
    if (String(invocation?.rawInput ?? '').trim().length > 0) {
        return { kind: 'error', text: USAGE }
    }

    const root = workspaceRoot(invocation, ctx)
    const name = workspaceName(root)
    const visualOut = path.join(root, OUT_DIR, `${name}-画面.txt`)
    const htmlOut = path.join(root, OUT_DIR, name, '画面.html')

    // ── 1. 画面筛选 ──
    const visual = await runTool(ctx, invocation, 'visual', { out: visualOut })
    if (!visual.ok) {
        return {
            kind: 'error',
            text: ['/render 中止：画面筛选失败', '', visual.text].join('\n'),
        }
    }

    // ── 2. 渲染 ──
    const html = await runTool(ctx, invocation, 'render', { note: [visualOut], out: htmlOut })
    if (!html.ok) {
        return {
            kind: 'error',
            text: ['/render 中止：渲染失败', '', visual.text, '', html.text].join('\n'),
        }
    }

    return {
        kind: 'success',
        text: [
            '/render 完成',
            `工作区：${root}`,
            `画面注释表：${visualOut}`,
            `画面：${htmlOut}`,
            '',
            visual.text,
            '',
            html.text,
        ].join('\n'),
    }
}

/**
 * 注册 /render。
 * @param {object} ctx 带 commands 与 tools 服务的上下文
 * @returns {unknown} 注册句柄
 */
export function registerRenderCommand(ctx) {
    return ctx.commands.register({
        name: 'render',
        description: '一键渲染：visual 出画面注释表 → render 出 画面.html（不接受参数）',
        handler: invocation => runRender(ctx, invocation),
    })
}
