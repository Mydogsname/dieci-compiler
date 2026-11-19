import { makeDecomposeTool } from './tools/decompose.js'
import { makeCheckNotesTool } from './tools/check_notes.js'
import { makeDieciTool } from './tools/dieci.js'
import { makeComposeTool } from './tools/compose.js'
import { makeSupplementTool } from './tools/supplement.js'
import { makeRenderTool } from './tools/render.js'
import { makeVisualTool } from './tools/visual.js'
import { registerDieciCommand } from './commands/dieci.js'
import { registerSupplementCommand } from './commands/supplement.js'
import { registerComposeCommand } from './commands/compose.js'
import { registerRenderCommand } from './commands/render.js'
import { DIECI_GUIDE } from './guide.js'

export const name = 'dieci-compiler'

// 只声明真正用到的宿主能力：tools 是六个工具的唯一依赖。
// llm 由 ctx.get('llm') 运行时取，缺了只是调不到模型，不会让插件停在 pending。
// commands / systemPrompt 走可选注入，宿主没有就自动降级。
export const inject = ['tools']

export function apply(ctx) {

  // 拆解：源正文 → 语义单元，自检通过才落盘
  ctx.tools.register(makeDecomposeTool({ ctx }))

  // 检查：语义文件 ↔ 源文件对账（只读）
  ctx.tools.register(makeCheckNotesTool())

  // 叠词（无题提取）：多份语义文件 → 注释（词：原句）+ 剩余文本
  ctx.tools.register(makeDieciTool({ ctx }))

  // 成品：注释 + 剩余文本 → 成稿
  ctx.tools.register(makeComposeTool({ ctx }))

  // 补充（有题提取）：剩余文本 + 题目 → 主题注释表
  ctx.tools.register(makeSupplementTool({ ctx }))

  // 画面渲染：注释表 → 一页 HTML，一次画完整张
  ctx.tools.register(makeRenderTool({ ctx }))

  // 画面筛选：注释表 → 画面专用注释表（只留画面词，逐字原样），给 render 当输入
  ctx.tools.register(makeVisualTool({ ctx }))

  // 系统提示段落：让每个会话默认明白叠词工作流的思路
  // 写法 A（优雅降级）：宿主没有 systemPrompt 服务时，其余工具照常工作
  ctx.inject(['systemPrompt'], (promptCtx) => {
    promptCtx.systemPrompt.section({
      name: 'tool:dieci',
      order: 116,
      text: DIECI_GUIDE,
    })
  })

  // 三条命令只是把工具串起来；宿主没有 commands 服务时，六个工具照常工作
  ctx.inject(['commands'], (cmdCtx) => {
    // /dieci：check_notes → decompose → check_notes → dieci（无题提取）
    registerDieciCommand(cmdCtx)

    // /supplement <题目>：有题提取，只做一步，不接 compose
    registerSupplementCommand(cmdCtx)

    // /compose [主题]：叠 叠词\ 下全部注释表 + 剩余文本 → 叠词\成品.txt
    registerComposeCommand(cmdCtx)

    // /render：visual 出画面注释表 → render 出 画面.html（不接受参数）
    registerRenderCommand(cmdCtx)
  })
}
