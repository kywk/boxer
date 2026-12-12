import type { Draft, Operation } from './api'

import { compile, execute, type Mock } from './program.ts'
export { validId } from './program.ts'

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
  try {
    compile(draft, operations)
    return ''
  } catch (error) {
    return error instanceof Error ? error.message : '流程格式錯誤。'
  }
}

export function simulate(draft: Draft, operations: Operation[], id: string, mocks: Mock[]) {
  return execute(compile(draft, operations), draft, id, mocks)
}
