import { z } from 'zod'

export const labels = {
  call: '呼叫操作', set: '設定變數', if: '條件分支', switch: '多路分支', fork: '平行匯合', each: '逐項迭代',
}
export type Kind = keyof typeof labels
export type Block = Instruction[]
type Instruction =
  | { op: 'call'; step: string; arg?: unknown; onError?: Block }
  | { op: 'set'; id: string; value: unknown }
  | { op: 'if'; test: unknown; then: Block; else: Block }
  | { op: 'switch'; value: unknown; cases: Record<string, Block>; default: Block }
  | { op: 'fork'; strategy: 'all'; branches: Block[] }
  | { op: 'each'; id: string; items: string; do: Block; yield: unknown; concurrency?: number }

// 只檢查視覺編輯所需的結構。範圍、來源與執行限制統一由模擬器檢查。
function schema(depth: number): z.ZodType<Block> {
  if (depth > 5) return z.array(z.never()).max(0)
  const child = schema(depth + 1)
  const text = z.string()
  const expr = z.unknown().nonoptional()
  return z.array(z.discriminatedUnion('op', [
    z.strictObject({ op: z.literal('call'), step: text, arg: z.unknown().optional(), onError: child.optional() }),
    z.strictObject({ op: z.literal('set'), id: text, value: expr }),
    z.strictObject({ op: z.literal('if'), test: expr, then: child, else: child }),
    z.strictObject({ op: z.literal('switch'), value: expr, cases: z.record(text, child), default: child }),
    z.strictObject({ op: z.literal('fork'), strategy: z.literal('all'), branches: z.array(child) }),
    z.strictObject({ op: z.literal('each'), id: text, items: text, do: child, yield: expr, concurrency: z.number().optional() }),
  ]))
}
const block = schema(1)
export const structure = z.strictObject({ program: block.optional(), onError: block.optional() })

export function create(op: Kind, steps: string[]): Instruction {
  const step = steps[0] ?? ''
  switch (op) {
    case 'call': return { op, step }
    case 'set': return { op, id: 'result', value: '$' + step }
    case 'if': return { op, test: true, then: [], else: [] }
    case 'switch': return { op, value: '$' + step + '.type', cases: { A: [] }, default: [] }
    case 'fork': return { op, strategy: 'all', branches: [[], []] }
    case 'each': return { op, id: 'results', items: '$' + step + '.items', do: [], yield: '$item', concurrency: 1 }
  }
}

export function b01(): Block {
  return [
    { op: 'fork', strategy: 'all', branches: [
      [{ op: 'call', step: 'customer' }],
      [{ op: 'call', step: 'policies' }],
    ] },
    { op: 'set', id: 'total', value: { count: '$policies.items' } },
  ]
}

export function outputs(nodes: Block): string[] {
  return nodes.flatMap(n => {
    switch (n.op) {
      case 'call': return ['$' + n.step]
      case 'each':
      case 'set': return ['$' + n.id]
      case 'fork': return n.branches.flatMap(outputs)
      case 'if': return outputs(n.then).filter(id => outputs(n.else).includes(id))
      case 'switch': return outputs(n.default).filter(id => Object.values(n.cases).every(branch => outputs(branch).includes(id)))
    }
  })
}
