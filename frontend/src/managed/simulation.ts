import type { Draft, Operation } from './api'

export function simulate(draft: Draft, operations: Operation[], id: string) {
  if (!id || draft.steps.length !== 2) throw new Error('請輸入客戶 ID 並設定兩個操作。')
  const path = (template: string) => template.replace('{id}', encodeURIComponent(id))
  const outputs = new Map<string, unknown>()
  const calls = draft.steps.map(step => {
    const op = operations.find(item => item.id === step.operationRef)
    if (!op || op.method !== 'GET' || !['customer', 'policies'].includes(op.id))
      throw new Error(step.id + ' 缺少核准操作或模擬資料，已停止。')
    if (!step.id || outputs.has(step.id)) throw new Error('節點名稱須填寫且不得重複。')
    const body = op.id === 'customer' ? { id, name: '測試客戶' } : { items: [{ id: 'P01' }] }
    outputs.set('$' + step.id, body)
    return { node: step.id, path: path(op.path), status: 200, body }
  })
  const body = Object.fromEntries(Object.entries(draft.response.body).map(([key, expression]) => {
    const [source, ...fields] = expression.split('.')
    let value = outputs.get(source ?? '')
    for (const field of fields) {
      value = value && typeof value === 'object' && Object.hasOwn(value, field)
        ? (value as Record<string, unknown>)[field] : undefined
    }
    if (value === undefined) throw new Error('找不到回應來源 ' + expression)
    return [key, value]
  }))
  return { request: { ...draft.trigger, path: path(draft.trigger.path) }, calls, response: { ...draft.response, body } }
}
