import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { drafts } from './manager/drafts.ts'
import { inspect, fields } from './prototype/document.ts'
import { simulate } from './prototype/trace.ts'

const source = readFileSync(new URL('./prototype/example.yaml', import.meta.url), 'utf8') + '# 保留註解\n'

test('A 修改、B 取消、重新載入與唯讀隔離', () => {
  const data = new Map()
  const store = { getItem: k => data.get(k), setItem: (k,v) => data.set(k,v) }
  const open = (id, writable = true) => drafts({ id, source, writable }, store)
  open('A').save(source + '# A')
  const before = open('B').read()
  open('B').save(source + '# B')
  open('B').save(before)
  open('D', false).save('denied')
  assert.equal(open('A').read(), source + '# A')
  assert.equal(open('B').read(), source)
  assert.equal(open('D').read(), source)
  assert.equal(data.size, 2)
})

test('解除並重接兩個輸入，保留原文與註解', () => {
  let text = source
  for (const key of fields) text = inspect(text).graph.map(key, false)
  assert.deepEqual(inspect(text).graph.links, [])
  for (const key of fields) text = inspect(text).graph.map(key, true)
  assert.equal(text, source)
})

test('YAML 錯誤有行列，修正後復原', () => {
  const broken = source + 'broken: ['
  assert.match(inspect(broken).issue, /第 \d+ 行，第 \d+ 欄/)
  assert.equal(inspect(broken).graph, undefined)
  assert.deepEqual(inspect(broken + ']').graph.links, fields)
})

test('Pin 與 503 重試順序、停用重試及平行起點', () => {
  const rows = simulate(true,true)
  assert.equal(rows[0].duration, 0)
  assert.deepEqual(rows.slice(1,4).map(e => [e.start,e.label]), [[0,'✕ 503 #1'],[60,'等待'],[160,'✓ 200 #2']])
  const failed = simulate(false,false)
  assert.equal(failed[0].start, failed[1].start)
  assert.equal(failed.at(-1).failed, true)
})
