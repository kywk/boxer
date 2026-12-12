export interface CaseSummary { caseId: string; name: string }
export interface Fixture {
  input: { id: string }
  mocks: Record<string, { status: number; body?: unknown; delayMs?: number }[]>
  expected?: Record<string, unknown>
}
export interface TestResult {
  status: number
  headers?: Record<string, string>
  body?: unknown
  calls: number
  elapsedMs: number
  trace: { nodeId: string; attempt: number; status: number; elapsedMs: number }[]
}

const sensitive = /authorization|cookie|password|passwd|secret|token|apikey|credential|privatekey|sessionid|密碼|權杖/i
const credential = /\b(?:bearer|basic)\s+\S+|-----BEGIN .*PRIVATE KEY-----|\beyJ[\w-]+\.[\w-]+\.[\w-]+|(?:password|secret|token|api[-_]?key)\s*[:=]/i

export function maskedText(value: string) {
  return credential.test(value) ? '••••' : value
}

export function maskedJSON(data: unknown) {
  return JSON.stringify(data, (key, value) =>
    sensitive.test(key.replace(/[-_\s]/g, '')) ? '••••'
      : typeof value === 'string' ? maskedText(value) : value, 2)
}

function record(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

export function validExpected(value: unknown) {
  return value === undefined || (record(value) && Object.keys(value).length > 0 &&
    Object.keys(value).every(k => ['status', 'headers', 'body', 'calls'].includes(k)))
}

// 物件不計鍵順序，陣列依序比較。只回報路徑，避免在差異中洩露原始值。
function difference(a: unknown, b: unknown, path: string): string {
  if (a === b) return ''
  if (Array.isArray(a) && Array.isArray(b)) {
    for (let i = 0; i < Math.max(a.length, b.length); i++) {
      const diff = difference(a[i], b[i], path + '[' + i + ']')
      if (diff) return diff
    }
    return ''
  }
  if (record(a) && record(b)) {
    for (const key of new Set([...Object.keys(a), ...Object.keys(b)])) {
      const next = path + '.' + key
      if (!Object.hasOwn(a, key) || !Object.hasOwn(b, key)) return next
      const diff = difference(a[key], b[key], next)
      if (diff) return diff
    }
    return ''
  }
  return path
}

export function compare(expected: Fixture['expected'], result: TestResult) {
  if (!expected) return '未設定預期結果'
  const counts: Record<string, number> = Object.create(null)
  for (const { nodeId } of result.trace) counts[nodeId] = (counts[nodeId] ?? 0) + 1
  const actual = { ...result, calls: record(expected.calls) ? counts : result.calls }
  for (const key of ['status', 'headers', 'body', 'calls'] as const) {
    if (!Object.hasOwn(expected, key)) continue
    const diff = difference(expected[key], actual[key], key)
    if (diff) return '第一個差異 · ' + diff
  }
  return '符合預期'
}
