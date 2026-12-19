// Run after build.sh with Node 22.18+. Adapt browser messaging to real worker threads.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { Worker } from 'node:worker_threads'
import { simulate, runJQ } from './index.ts'

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
const script = read('../public/engine/worker.js')
const wasm = readFileSync(new URL('../public/engine/boxer.wasm', import.meta.url))
globalThis.document = { baseURI: 'https://example.invalid/manager/index.html' }
globalThis.fetch = async url => {
  assert.equal(url.pathname, '/manager/engine/boxer.wasm')
  return new Response(wasm)
}
let terminated = 0
globalThis.Worker = class extends Worker {
  constructor(url) {
    assert.equal(url.pathname, '/manager/engine/worker.js')
    super(`
      const { parentPort } = require('node:worker_threads')
      globalThis.self = globalThis
      self.fetch = undefined
      self.postMessage = data => parentPort.postMessage(data)
      parentPort.on('message', data => self.onmessage({ data }))
      ${script}
    `, { eval: true })
    this.on('message', data => this.onmessage({ data }))
    this.on('error', error => this.onerror(error))
  }
  terminate() {
    terminated++
    return super.terminate()
  }
}

const [flow, env, suite] = ['composition', 'environment', 'tests']
  .map(name => read(`../../../docs/composition/examples/${name}.yaml`))
const reply = await simulate(flow, env, suite, 'active-only')
assert.deepEqual(reply, {
  status: 200, headers: { 'Content-Type': 'application/json' },
  body: { id: 'C001', name: 'Alice', activePolicies: ['P001'] },
})
assert.deepEqual(await simulate(flow, env, suite, ''), { passed: 1 })
await assert.rejects(simulate(flow, env, suite.replace('[P001]', '[P002]'), ''), /mismatch/)
await assert.rejects(simulate(flow, env, suite, 'missing'), /unknown case/)
console.log('Simulation and suite OK', reply)
assert.deepEqual(await runJQ('.activePolicies[]', reply.body, 'array'), ['P001'])
assert.equal(await runJQ('1,2', {}, 'first'), 1)
await assert.rejects(runJQ('range(1025)', {}, 'array'), /limit/)
await assert.rejects(runJQ('include "external"; .', {}, 'single'), /compile/)
const before = terminated
await assert.rejects(runJQ('repeat(0) | empty', {}, 'single'), /timeout|deadline/)
assert.equal(terminated, before + 1)
assert.equal(await runJQ('null', {}, 'single'), null)
console.log('jq, timeout, termination and recovery OK')
