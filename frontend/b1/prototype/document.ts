import { isScalar, parseDocument } from 'yaml'

export const fields = ['customer', 'policies'] as const
export type Field = typeof fields[number]
export const nodes = [...fields, 'compose', 'result'] as const
export type NodeId = typeof nodes[number]

export function inspect(source: string) {
  const doc = parseDocument(source)
  const error = doc.errors[0]
  if (error) {
    const pos = error.linePos?.[0]
    return { issue: `第 ${pos?.line} 行，第 ${pos?.col} 欄 · ${error.message.split('\n')[0]}`, offset: error.pos[0] }
  }
  const name = doc.getIn(['metadata', 'name'])
  const path = doc.getIn(['spec', 'endpoint', 'path'])
  if (typeof name !== 'string' || typeof path !== 'string' ||
      nodes.some((id, i) => doc.getIn(['spec', 'nodes', i, 'id']) !== id)) {
    return { issue: '原型需要範例的名稱、端點及四個原始節點順序', offset: 0 }
  }
  const input = (field: Field) => doc.getIn(['spec', 'nodes', 2, 'inputs', field], true)
  const links = fields.filter(field => {
    const value = input(field)
    return isScalar(value) && value.value === field + '.body'
  })
  function map(field: Field, connected: boolean) {
    const value = input(field)
    if (!isScalar(value) || !value.range) return
    const [start, end] = value.range
    return source.slice(0, start) + (connected ? field + '.body' : 'null') + source.slice(end)
  }
  return { graph: { name, path, links, map }, issue: '', offset: 0 }
}
