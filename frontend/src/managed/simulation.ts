import type { Draft, Operation } from './api'

export const validId = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/

export function sample(operation: string, id: string) {
  if (operation === 'customer') return JSON.stringify({ id, name: '測試客戶' })
  if (operation === 'policies') return JSON.stringify({ items: [{ id: 'P01' }] })
  return ''
}

export function fields(root: string, text: string) {
  const paths = [root]
  function visit(value: unknown, prefix: string) {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return
    for (const [key, child] of Object.entries(value)) {
      if (paths.length >= 200) return
      if (!key || key.includes('.')) continue
      const path = prefix + '.' + key
      paths.push(path)
      visit(child, path)
    }
  }
  try { visit(JSON.parse(text), root) } catch { /* 編輯中的 JSON 仍可選取整個節點。 */ }
  return paths
}

export function issue(draft: Draft, operations: Operation[]) {
  if (!draft.steps.length || draft.steps.length > 30) return '請設定 1 至 30 個節點。'
  const ids = new Set<string>()
  for (const step of draft.steps) {
    if (!validId.test(step.id) || ids.has(step.id)) return '節點 ID 格式錯誤或重複。'
    ids.add(step.id)
    if (!operations.some(op => op.id === step.operationRef && op.method === 'GET'))
      return step.id + ' 找不到已授權的 GET 操作，請重新選取或確認授權。'
  }
  const expressions = Object.values(draft.response.body)
  if (!expressions.length) return '請至少設定一個回應欄位。'
  for (const expression of expressions) {
    const [source, ...keys] = expression.split('.')
    if (!source?.startsWith('$') || !ids.has(source.slice(1)) || keys.includes(''))
      return '請修正回應來源 ' + expression
  }
  return ''
}

export function simulate(draft: Draft, operations: Operation[], id: string, mocks: string[]) {
  const error = issue(draft, operations)
  if (error) throw new Error(error)
  const path = (template: string) => {
    if (template.includes('{id}') && !id) throw new Error('請輸入路徑參數 ID。')
    return template.replace('{id}', encodeURIComponent(id))
  }
  const outputs = new Map<string, unknown>()
  const calls = draft.steps.map((step, i) => {
    const op = operations.find(item => item.id === step.operationRef)!
    let body: unknown
    try { body = JSON.parse(mocks[i] ?? '') }
    catch { throw new Error(step.id + ' 缺少模擬資料或 JSON 格式錯誤，已停止。') }
    outputs.set('$' + step.id, body)
    return { node: step.id, path: path(op.path), status: 200, body }
  })
  const body = Object.fromEntries(Object.entries(draft.response.body).map(([key, expression]) => {
    const [source, ...keys] = expression.split('.')
    let value = outputs.get(source ?? '')
    for (const field of keys) {
      value = value && typeof value === 'object' && !Array.isArray(value) && Object.hasOwn(value, field)
        ? (value as Record<string, unknown>)[field] : undefined
    }
    if (value === undefined) throw new Error('找不到回應來源 ' + expression)
    return [key, value]
  }))
  return { request: { ...draft.trigger, path: path(draft.trigger.path) }, calls, response: { ...draft.response, body } }
}
