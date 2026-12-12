// 只編譯契約列出的運算，絕不將使用者輸入交給動態求值器。
const reference = /^\$[A-Za-z_][A-Za-z0-9_]{0,63}(?:\.[A-Za-z_][A-Za-z0-9_-]*)*$/
const forbidden = new Set(['__proto__', 'prototype', 'constructor'])

export function isReference(value: string) {
  return reference.test(value) && !value.slice(1).split('.').some(key => forbidden.has(key))
}

export class InvalidInput {
  constructor(text: string) { this.text = text }
  text: string
  toJSON() { return { $invalid: this.text } }
}

function literal(text: string) {
  return JSON.parse(text, (key, value) => {
    if (forbidden.has(key) || (typeof value === 'number' && !Number.isFinite(value)))
      throw new Error('不支援的 JSON 值')
    return value
  })
}

export function compile(text: string, jsonOnly = false): unknown {
  const input = text.trim()
  try {
    if (jsonOnly) return input ? literal(input) : undefined
    if (isReference(input)) return input
    const count = /^\$count\(([^()]*)\)$/.exec(input)
    if (count && isReference(count[1]!.trim())) return { count: count[1]!.trim() }
    const equals = /^(\$[\w.-]+)\s*=\s*(.+)$/.exec(input)
    if (equals && isReference(equals[1]!)) {
      const right = equals[2]!
      const value = isReference(right) ? right : literal(right)
      if (value === null || ['number', 'boolean', 'string'].includes(typeof value)) {
        if (typeof value !== 'string' || !value.startsWith('$') || right === value)
          return { eq: [equals[1], value] }
      }
    }
    const value = literal(input)
    if (typeof value === 'string' && value.startsWith('$')) return new InvalidInput(text)
    if (value && typeof value === 'object' && ('eq' in value || 'count' in value)) return new InvalidInput(text)
    return value
  } catch { return new InvalidInput(text) }
}

function operand(value: unknown) {
  return typeof value === 'string' && isReference(value) ? value : JSON.stringify(value)
}

export function display(value: unknown, jsonOnly = false): string {
  if (value instanceof InvalidInput) return value.text
  if (value === undefined) return ''
  if (jsonOnly) return JSON.stringify(value)
  if (value && typeof value === 'object' && Object.keys(value).length === 1) {
    if ('count' in value && typeof value.count === 'string') return '$count(' + value.count + ')'
    if ('eq' in value && Array.isArray(value.eq)) return value.eq.map(operand).join(' = ')
  }
  return operand(value)
}
