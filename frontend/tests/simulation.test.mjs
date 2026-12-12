// 在 frontend 執行 node --experimental-strip-types --test tests/simulation.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { issue, simulate } from '../src/managed/simulation.ts'

const operations = ['a', 'b'].map(id => ({ id, method: 'GET', path: '/' + id + '/{id}' }))
const call = (step, options) => ({ op: 'call', step, ...options })
const set = (id, value) => ({ op: 'set', id, value })
const fork = (...branches) => ({ op: 'fork', strategy: 'all', branches })
const each = (id, step) => ({
  op: 'each', id, items: '$items', concurrency: 10,
  do: [call(step, { arg: '$item' })], yield: '$' + step,
})
function draft(program, source = '$a', options = {}) {
  return {
    draftVersion: 1, name: '測試', trigger: { host: 'example.test', method: 'GET', path: '/{id}' },
    steps: [{ id: 'a', operationRef: 'a', ...options }, { id: 'b', operationRef: 'b' }],
    program, response: { status: 200, headers: { 'X-Boxer-Test': 'ok' }, body: { result: source } },
  }
}
const run = (flow, ...mocks) => simulate(flow, operations, 'x/y', mocks)

test('D2/D3 原始 JSON、順序、路徑與授權', () => {
  const flow = draft(undefined, '$a.status')
  const out = run(flow, '{"status":503}', 'null')
  assert.deepEqual(out.request, { ...flow.trigger, path: '/x%2Fy' })
  assert.deepEqual(out.calls, [
    { node: 'a', path: '/a/x%2Fy', status: 200, body: { status: 503 } },
    { node: 'b', path: '/b/x%2Fy', status: 200, body: null },
  ])
  assert.deepEqual(out.response, { ...flow.response, body: { result: 503 } })
  assert.ok(issue(flow, [operations[0]]))
  assert.ok(issue(flow, [{ ...operations[0], method: 'POST' }, operations[1]]))
})

test('RT02 僅執行命中路徑，未命中時選擇 default，追蹤排除本文', () => {
  const flow = draft([
    set('flag', true),
    { op: 'if', test: { eq: ['$flag', true] }, then: [call('a')], else: [set('a', null)] },
    { op: 'switch', value: '$a.kind', cases: { other: [call('b')] }, default: [set('b', { count: '$a.items' })] },
  ], '$b')
  const out = run(flow, '{"kind":"private-value","items":[1,2]}')
  assert.equal(out.response.body.result, 2)
  assert.deepEqual(out.calls.map(c => c.node), ['a'])
  assert.deepEqual(out.trace.map(t => t.exit).filter(Boolean), ['then', 'default'])
  assert.doesNotMatch(JSON.stringify(out.trace), /private-value/)
  flow.program[1].test = 1
  assert.throws(() => run(flow), { status: 500 })
})

test('RT03 多步快照隔離、反序完成與合併', () => {
  const flow = draft([fork([call('a'), set('n', { count: '$a' })], [call('b'), set('m', '$b')])], '$n')
  flow.response.body.other = '$m'
  const out = run(flow, [{ body: [1], delayMs: 90 }], [{ body: 2, delayMs: 10 }])
  assert.deepEqual(out.response.body, { result: 1, other: 2 })
  assert.equal(out.trace[0].durationMs, 90)
  assert.deepEqual(out.trace.filter(t => t.op === 'branch').map(t => t.durationMs), [90, 10])
  assert.ok(issue(draft([fork([call('a')], [set('b', '$a')])]), operations))
  assert.ok(issue(draft([fork([call('a')], [set('a', 1)])]), operations))
})

test('RT04 重試、固定等待、備援與略過', () => {
  const flow = draft([call('a')], '$a', { maxAttempts: 3, delayMs: 0, timeoutMs: 0 })
  const unavailable = [{ status: 503 }]
  assert.throws(() => run(flow, unavailable), e =>
    e.status === 502 && e.trace[0].attempts === 3 && e.trace[0].durationMs === 200)
  assert.throws(() => run(flow, [{ status: 404 }]), e => e.trace[0].attempts === 1)
  const ok = run(flow, [{ error: 'connection' }, { status: 204 }])
  assert.equal(ok.response.body.result, null)
  assert.equal(ok.calls.length, 2)
  flow.steps[0].optional = true
  assert.equal(run(flow, unavailable).trace[0].result, 'skipped')
  flow.steps[0].fallback = []
  const out = run(flow, unavailable)
  assert.deepEqual(out.response.body.result, [])
  assert.equal(out.trace[0].result, 'fallback')
})

test('RT05 節點處理後再進全域一次，缺少模擬資料直接停止', t => {
  const fetch = t.mock.method(globalThis, 'fetch', () => assert.fail('不得連線'))
  const flow = draft([call('a', { onError: [call('b'), set('a', '$b')] })])
  flow.onError = [set('a', 'recovered')]
  const fail = [{ status: 500 }]
  assert.equal(run(flow, fail, '1').response.body.result, 1)
  assert.equal(run(flow, fail, fail).response.body.result, 'recovered')
  assert.throws(() => run(flow, fail), /b 缺少模擬/)
  flow.onError = [call('a')]
  assert.throws(() => run(flow, fail, fail), e => e.trace.length === 3 && e.status === 502)
  assert.equal(fetch.mock.callCount(), 0)
})

test('RT06 迭代順序、共用名額與第 31 次派送', () => {
  const list = n => Array.from({ length: n }, (_, i) => i)
  const flow = draft([set('items', []), each('out', 'a')], '$out')
  assert.deepEqual(run(flow).response.body.result, [])
  flow.program[0].value = list(20)
  const samples = list(20).map(body => ({ body, delayMs: 20 - body }))
  const out = run(flow, samples)
  assert.deepEqual(out.response.body.result, list(20))
  assert.equal(out.calls[19].path, '/a/19')
  assert.equal(out.trace.at(-1).index, 19)
  flow.program[0].value = list(21)
  flow.onError = [set('out', [])]
  assert.throws(() => run(flow), /20 項/)
  flow.program[1] = fork([each('out', 'a')], [each('other', 'b')])
  flow.program[0].value = list(15)
  const slow = [{ body: true, delayMs: 50 }]
  assert.equal(run(flow, slow, slow).trace[1].durationMs, 150)
  flow.program[0].value = list(16)
  assert.throws(() => run(flow, slow, slow), e =>
    /30 次/.test(e.message) && e.trace.reduce((n, t) => n + t.attempts, 0) === 30)
})

test('RT07 拒絕未支援語法、危險參照、超限及未選中分支內的錯誤', () => {
  for (const source of ['$a.__proto__', '$a.constructor', '$a.prototype', '$a.0', '$a[0]', '$a..x', '$b'])
    assert.ok(issue(draft([call('a')], source), operations))
  for (const program of [
    [], null, [call('a', { url: 'invalid' })], [call('a', { onError: [set('b', 0)] })],
    [set('a', { eq: [1] })], [{ ...fork([call('a')], [call('b')]), strategy: 'race' }],
    [{ op: 'if', test: true, then: [call('a')], else: [{ op: 'eval' }] }],
    [set('a', null), ...Array.from({ length: 50 }, (_, i) => set('v' + i, i))],
  ]) assert.ok(issue(draft(program), operations))
  for (const options of [{ fallback: null }, { maxAttempts: 4 }, { timeoutMs: 3001 }, { delayMs: -1 }, { optional: 1 }])
    assert.ok(issue(draft([call('a')], '$a', options), operations))
})

test('RT08 期限與回應大小硬上限不得由錯誤分支攔截', () => {
  const flow = draft([call('a'), call('b')], '$a', { maxAttempts: 3, optional: true })
  flow.onError = [set('a', 1)]
  assert.throws(() => run(flow, [{ error: 'timeout' }], [{ delayMs: 900, body: 1 }]), { status: 504 })
  assert.throws(() => run(flow, JSON.stringify('測'.repeat(700000))), /2 MB/)
})
