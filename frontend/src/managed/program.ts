import type { Draft, Operation } from './api'

export const validId = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/
type Vars = Map<string, unknown>
type Value = (vars: Vars) => unknown
type Step = Draft['steps'][number]
type Binding = { step: Step; path: string; index: number }

// 字串永遠是原始 JSON。序列按該節點的派送次序取用，最後一筆可重複使用。
export type Mock = string | { status?: number; body?: unknown; delayMs?: number; error?: 'connection' | 'timeout' }[]
interface Trace {
  op: string
  node: string
  location: string
  startMs: number
  durationMs: number
  attempts: number
  result: 'success' | 'failed' | 'fallback' | 'skipped' | 'handled'
  exit?: string
  index?: number
}
type Call = { node: string; path: string; status: number; body: unknown }
type State = {
  id: string
  mocks: Mock[]
  used: number[]
  calls: Call[]
  trace: Trace[]
  running: Set<Trace>
  now: number
}

class Failure extends Error {
  status: number
  constructor(message: string, status = 500) {
    super(message)
    this.status = status
  }
}
function check(ok: unknown, message: string): asserts ok {
  if (!ok) throw new Error(message)
}
function record(v: unknown): v is Record<string, unknown> {
  return !!v && typeof v === 'object' && !Array.isArray(v) &&
    (Object.getPrototypeOf(v) === Object.prototype || Object.getPrototypeOf(v) === null)
}
function safe(key: string) {
  return !['__proto__', 'constructor', 'prototype'].includes(key)
}
function name(v: unknown): string {
  check(typeof v === 'string' && validId.test(v) && safe(v), '節點 ID 格式錯誤。')
  return v
}
function literal(v: unknown, depth = 0): void {
  check(depth <= 50, 'JSON 巢狀過深。')
  if (Array.isArray(v)) v.forEach(x => literal(x, depth + 1))
  else if (record(v)) {
    for (const [key, child] of Object.entries(v)) {
      check(safe(key) && !key.startsWith('$'), '不支援的 JSON 鍵。')
      literal(child, depth + 1)
    }
  } else check(v === null || typeof v === 'string' || typeof v === 'boolean' || Number.isFinite(v), '需要 JSON 常值。')
}
function reference(v: unknown, names: Set<string>): Value {
  check(typeof v === 'string' && v.startsWith('$'), '需要 $ 來源參照。')
  const [root, ...keys] = v.slice(1).split('.')
  check(root && names.has(root) && keys.every(k => safe(k) && /^[A-Za-z_][\w-]*$/.test(k)), '來源無效或尚未定義。')
  return vars => {
    let value = vars.get(root)
    for (const key of keys) {
      if (!record(value) || !Object.hasOwn(value, key)) throw new Failure('找不到回應來源 ' + v)
      value = value[key]
    }
    if (value === undefined) throw new Failure('找不到回應來源 ' + v)
    return value
  }
}
function expression(v: unknown, names: Set<string>, depth = 0): Value {
  check(depth <= 50, '運算巢狀過深。')
  if (typeof v === 'string' && v.startsWith('$')) return reference(v, names)
  if (record(v) && Object.hasOwn(v, 'count')) {
    check(Object.keys(v).length === 1, 'count 格式錯誤。')
    const get = reference(v.count, names)
    return vars => {
      const items = get(vars)
      if (!Array.isArray(items)) throw new Failure('count 需要陣列。')
      return items.length
    }
  }
  if (record(v) && Object.hasOwn(v, 'eq')) {
    check(Object.keys(v).length === 1 && Array.isArray(v.eq) && v.eq.length === 2, 'eq 格式錯誤。')
    const left = expression(v.eq[0], names, depth + 1)
    const right = expression(v.eq[1], names, depth + 1)
    return vars => {
      const a = left(vars), b = right(vars)
      if (typeof a !== typeof b || (typeof a === 'object' && (a !== null || b !== null)))
        throw new Failure('eq 需要同型別純量。')
      return a === b
    }
  }
  literal(v)
  return () => v
}

// 產生器只在等待或建立平行工作時暫停。所有分支共用同一個虛擬時鐘與派送佇列。
type Job = Generator<number | Group | { dispatch: () => number }, void>
type Group = { jobs: Job[]; limit: number }
type Block = (s: State, vars: Vars) => Job
type Action = (s: State, vars: Vars, trace: Trace) => Job
function schedule(s: State, root: Job) {
  const queue: { at: number; run: () => void }[] = []
  const waiting: (() => void)[] = []
  let active = 0
  function spawn(job: Job, done: (failure?: Failure) => void) {
    function resume(failure?: Failure) {
      let next
      try { next = failure ? job.throw(failure) : job.next() }
      catch (e) {
        if (!(e instanceof Failure)) throw e
        return done(e)
      }
      if (next.done) return done()
      const event = next.value
      if (typeof event === 'number') {
        queue.push({ at: s.now + event, run: resume })
        return
      }
      if ('dispatch' in event) {
        const start = () => {
          active++
          queue.push({ at: s.now + event.dispatch(), run() {
            active--
            waiting.shift()?.()
            resume()
          } })
        }
        if (active < 10) start()
        else waiting.push(start)
        return
      }
      const { jobs } = event
      const errors: Failure[] = []
      let cursor = 0, remaining = jobs.length
      function launch() {
        const i = cursor++
        spawn(jobs[i]!, error => {
          if (error) errors[i] = error
          if (--remaining === 0) resume(errors.find(Boolean))
          else if (cursor < jobs.length) launch()
        })
      }
      if (!remaining) resume()
      else for (let i = 0; i < Math.min(event.limit, jobs.length); i++) launch()
    }
    queue.push({ at: s.now, run: resume })
  }
  spawn(root, error => { if (error) throw error })
  while (queue.length) {
    queue.sort((a, b) => a.at - b.at)
    const { at, run } = queue.shift()!
    if (at >= 10000) {
      s.now = 10000
      throw Object.assign(new Error('已達流程期限。'), { status: 504 })
    }
    s.now = at
    run()
  }
}

function path(template: string, id: string) {
  if (template.includes('{id}') && !id) throw new Error('請輸入路徑參數 ID。')
  return template.replace('{id}', encodeURIComponent(id))
}
function* invoke(s: State, vars: Vars, binding: Binding, id: unknown, t: Trace): Job {
  const { step, index } = binding
  if (typeof id !== 'string' && !Number.isFinite(id)) throw new Failure('路徑參數格式錯誤。')
  const target = path(binding.path, String(id))
  const mock = s.mocks[index]
  const timeout = step.timeoutMs || 3000
  const attempts = step.maxAttempts || 1
  for (;;) {
    const call: Call = { node: step.id, path: target, status: 0, body: null }
    let timedOut = false
    yield { dispatch() {
      check(s.calls.length < 30, '超過 30 次呼叫上限。')
      const n = s.used[index] ?? 0
      s.used[index] = n + 1
      const message = step.id + ' 缺少模擬資料或 JSON 格式錯誤，已停止。'
      let sample: Exclude<Mock, string>[number] | undefined
      if (typeof mock === 'string') {
        check(new TextEncoder().encode(mock).length <= 2_000_000, '模擬回應超過 2 MB。')
        try { sample = { body: JSON.parse(mock) as unknown } }
        catch { throw new Error(message) }
      } else sample = mock?.[Math.min(n, mock.length - 1)]
      check(sample && (!sample.error || ['connection', 'timeout'].includes(sample.error)), message)
      const delay = sample.delayMs ?? 0
      const status = sample.status ?? 200
      check(Number.isSafeInteger(delay) && delay >= 0 && Number.isInteger(status) && status >= 100 && status <= 599, message)
      timedOut = sample.error === 'timeout' || delay >= timeout
      call.status = timedOut ? 504 : sample.error === 'connection' ? 502 : status
      if (call.status >= 200 && call.status < 300 && call.status !== 204) {
        check(sample.body !== undefined, message)
        check(new TextEncoder().encode(JSON.stringify(sample.body)).length <= 2_000_000, '模擬回應超過 2 MB。')
        call.body = sample.body
      }
      s.calls.push(call)
      t.attempts++
      return timedOut ? timeout : delay
    } }
    if (call.status >= 200 && call.status < 300) {
      vars.set(step.id, call.body)
      return
    }
    if (t.attempts >= attempts || ![502, 503, 504].includes(call.status))
      throw new Failure(step.id + ' 呼叫失敗。', timedOut ? 504 : 502)
    yield step.delayMs || 100
  }
}

function tracked(op: string, node: string, location: string, action: Action): Block {
  return function* (s, vars) {
    check(s.trace.length < 10000, '模擬展開過多，已停止。')
    const t: Trace = { op, node, location, startMs: s.now, durationMs: 0, attempts: 0, result: 'failed' }
    const index = vars.get('index')
    if (typeof index === 'number') t.index = index
    s.trace.push(t)
    s.running.add(t)
    try {
      yield* action(s, vars, t)
      if (t.result === 'failed') t.result = 'success'
    } finally {
      s.running.delete(t)
      t.durationMs = s.now - t.startMs
    }
  }
}

function bindings(draft: Draft, operations: Operation[]) {
  check(draft.steps.length && draft.steps.length <= 30, '請設定 1 至 30 個節點。')
  const table = new Map<string, Binding>()
  draft.steps.forEach((step, index) => {
    const id = name(step.id)
    check(!table.has(id), '節點 ID 重複。')
    const op = operations.find(o => o.id === step.operationRef && o.method === 'GET')
    check(op, id + ' 找不到已授權的 GET 操作，請重新選取或確認授權。')
    check(Object.keys(step).every(k => ['id','operationRef','optional','fallback','maxAttempts','timeoutMs','delayMs'].includes(k)), id + ' 含不支援的設定。')
    check(step.optional === undefined || typeof step.optional === 'boolean', id + ' optional 格式錯誤。')
    if (step.fallback !== undefined) {
      check(step.optional, id + ' 必要操作不得設定 fallback。')
      literal(step.fallback)
    }
    for (const [key, max] of [['maxAttempts', 3], ['timeoutMs', 3000], ['delayMs', 1000]] as const) {
      const n = step[key]
      check(n === undefined || (Number.isInteger(n) && n >= 0 && n <= max), id + ' 的 ' + key + ' 超出範圍。')
    }
    table.set(id, { step, path: op.path, index })
  })
  return table
}

// visible 是所有路徑都能讀取的名稱，written 包含任一路徑可能寫入的名稱。
export function compile(draft: Draft, operations: Operation[]) {
  const table = bindings(draft, operations)
  let count = 0
  type Compiled = { run: Block; visible: Set<string>; written: Set<string> }
  function block(raw: unknown, input: Set<string>, at: string, depth = 1): Compiled {
    check(depth <= 5 && Array.isArray(raw) && (raw.length || at.endsWith('.do')), at + ' 需要指令陣列，深度上限 5。')
    const visible = new Set(input), written = new Set<string>()
    function add(id: string, definite = true) {
      check(!input.has(id) && !written.has(id), at + ' 輸出重複 ' + id)
      written.add(id)
      if (definite) visible.add(id)
    }
    const actions = raw.map((v: unknown, i): Block => {
      const loc = at + '[' + i + ']'
      check(++count <= 50, '流程超過 50 個指令。')
      check(record(v) && typeof v.op === 'string', loc + ' 指令格式錯誤。')
      const op = v.op
      const keys = (...allowed: string[]) => {
        check(Object.keys(v).every(k => k === 'op' || allowed.includes(k)), loc + ' 不支援此欄位。')
      }
      const child = (data: unknown, suffix: string, scope = visible) => block(data, scope, loc + '.' + suffix, depth + 1)
      if (op === 'set') {
        keys('id', 'value')
        const id = name(v.id), get = expression(v.value, visible)
        add(id)
        return tracked(op, id, loc, function* (_, vars) { vars.set(id, get(vars)) })
      }
      if (op === 'call') {
        keys('step', 'arg', 'onError')
        const id = name(v.step), binding = table.get(id)
        check(binding, loc + ' 找不到操作 ' + id)
        const { step } = binding
        const arg = v.arg === undefined ? undefined : expression(v.arg, visible)
        const handler = v.onError === undefined ? undefined : child(v.onError, 'onError')
        if (handler) check(!step.optional && handler.visible.has(id), loc + ' 錯誤分支須提供同名輸出且不可搭配選用操作。')
        add(id)
        return tracked(op, id, loc, function* (s, vars, t) {
          const value = arg ? arg(vars) : s.id
          try { yield* invoke(s, vars, binding, value, t) }
          catch (e) {
            if (!(e instanceof Failure)) throw e
            if (handler) {
              const local = new Map(vars)
              yield* handler.run(s, local)
              vars.set(id, local.get(id))
              t.result = 'handled'
            } else if (step.optional) {
              vars.set(id, step.fallback ?? null)
              t.result = step.fallback === undefined ? 'skipped' : 'fallback'
            } else throw e
          }
        })
      }
      if (op === 'if' || op === 'switch') {
        const routes = new Map<string, Compiled>()
        const test = expression(op === 'if' ? v.test : v.value, visible)
        if (op === 'if') {
          keys('test', 'then', 'else')
          routes.set('then', child(v.then, 'then'))
          routes.set('else', child(v.else, 'else'))
        } else {
          keys('value', 'cases', 'default')
          check(record(v.cases), loc + ' cases 格式錯誤。')
          for (const [key, data] of Object.entries(v.cases)) {
            check(safe(key), loc + ' 無效 case。')
            routes.set(key, child(data, 'cases.' + routes.size))
          }
        }
        const otherwise = op === 'switch' ? child(v.default, 'default') : undefined
        const choices = [...routes.values()]
        if (otherwise) choices.push(otherwise)
        for (const id of new Set(choices.flatMap(c => [...c.written]))) add(id, choices.every(c => c.visible.has(id)))
        return tracked(op, loc, loc, function* (s, vars, t) {
          const value = test(vars)
          if (op === 'if' ? typeof value !== 'boolean' : typeof value !== 'string')
            throw new Failure(loc + ' 條件型別錯誤。')
          const key = op === 'if' ? (value ? 'then' : 'else') : String(value)
          const selected = routes.get(key) ?? otherwise!
          t.exit = op === 'if' ? key : selected === otherwise ? 'default' : 'case-' + choices.indexOf(selected)
          yield* selected.run(s, vars)
        })
      }
      if (op === 'fork') {
        keys('strategy', 'branches')
        check(v.strategy === 'all' && Array.isArray(v.branches) && v.branches.length >= 2 && v.branches.length <= 10, loc + ' 僅支援 all 與 2 至 10 個分支。')
        const branches = v.branches.map((data, j) => {
          const branch = child(data, 'branches.' + j)
          const path = loc + '.branches.' + j
          return { ...branch, run: tracked('branch', path, path, branch.run) }
        })
        for (const b of branches) for (const id of b.written) add(id, b.visible.has(id))
        return tracked(op, loc, loc, function* (s, vars) {
          const snapshots = branches.map(() => new Map(vars))
          yield { jobs: branches.map((b, j) => b.run(s, snapshots[j]!)), limit: 10 }
          branches.forEach((b, j) => {
            const local = snapshots[j]!
            for (const id of b.written) if (local.has(id)) vars.set(id, local.get(id))
          })
        })
      }
      if (op === 'each') {
        keys('id', 'items', 'do', 'yield', 'concurrency')
        const id = name(v.id), items = reference(v.items, visible)
        const limit = v.concurrency === undefined ? 1 : v.concurrency
        check(typeof limit === 'number' && Number.isInteger(limit) && limit >= 1 && limit <= 10, loc + ' concurrency 需為 1 至 10。')
        const body = child(v.do, 'do', new Set([...visible, 'item', 'index']))
        const collect = expression(v.yield, body.visible)
        add(id)
        return tracked(op, id, loc, function* (s, vars) {
          const list = items(vars)
          if (!Array.isArray(list)) throw new Failure(loc + ' 需要陣列。')
          check(list.length <= 20, loc + ' 超過 20 項。')
          const results: unknown[] = []
          const jobs = list.map(function* (item, index) {
            const local = new Map(vars).set('item', item).set('index', index)
            yield* body.run(s, local)
            results[index] = collect(local)
          })
          yield { jobs, limit }
          vars.set(id, results)
        })
      }
      throw new Error(loc + ' 不支援的指令。')
    })
    return { visible, written, run: function* (s, vars) {
      for (const action of actions) yield* action(s, vars)
    } }
  }
  const main = block(draft.program === undefined ? draft.steps.map(step => ({ op: 'call', step: step.id })) : draft.program, new Set(), 'program')
  const handler = draft.onError === undefined ? undefined : block(draft.onError, new Set(), 'onError')
  const fields = Object.entries(draft.response.body)
  check(fields.length, '請至少設定一個回應欄位。')
  const mappings = fields.map(([key, ref]) => {
    check(safe(key), '回應欄位名稱無效。')
    return { key, get: reference(ref, main.visible) }
  })
  const render = (vars: Vars) => Object.fromEntries(mappings.map(({ key, get }) => [key, get(vars)]))
  return { main, handler, render }
}

export function execute(plan: ReturnType<typeof compile>, draft: Draft, id: string, mocks: Mock[]) {
  const request = { ...draft.trigger, path: path(draft.trigger.path, id) }
  const s: State = { id, mocks, used: [], calls: [], trace: [], running: new Set(), now: 0 }
  const vars: Vars = new Map()
  let body: Record<string, unknown> = {}
  function* run(): Job {
    try {
      yield* plan.main.run(s, vars)
      body = plan.render(vars)
    } catch (e) {
      if (!(e instanceof Failure) || !plan.handler) throw e
      yield* plan.handler.run(s, vars)
      body = plan.render(vars)
    }
  }
  try { schedule(s, run()) }
  catch (e) {
    // 硬上限可在產生器暫停時中止排程，因此須補齊尚未結束的節點。
    for (const t of s.running) t.durationMs = s.now - t.startMs
    if (e instanceof Error) Object.assign(e, { trace: s.trace })
    throw e
  }
  return { request, calls: s.calls, response: { ...draft.response, body }, trace: s.trace }
}
