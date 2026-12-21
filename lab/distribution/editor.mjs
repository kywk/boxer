// Use the Editor's own client and real Go WASM worker without a browser or network.
import { readFileSync } from 'node:fs'
import { Worker } from 'node:worker_threads'
import { pathToFileURL } from 'node:url'
import { resolve } from 'node:path'

const [engine, client, jobsFile] = process.argv.slice(2)
const script = readFileSync(resolve(engine, 'worker.js'), 'utf8')
const wasm = readFileSync(resolve(engine, 'boxer.wasm'))
const { simulate } = await import(pathToFileURL(client).href)
globalThis.document = { baseURI: 'https://qa.invalid/index.html' }
globalThis.fetch = async url => {
  if (url.href !== 'https://qa.invalid/engine/boxer.wasm') throw Error('unexpected URL')
  return new Response(wasm)
}
globalThis.Worker = class extends Worker {
  constructor(url) {
    if (url.href !== 'https://qa.invalid/engine/worker.js') throw Error('unexpected worker')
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
}
for (const job of JSON.parse(readFileSync(jobsFile, 'utf8'))) {
  try {
    const reply = await simulate(...[job.flow, job.env, job.suite].map(p => readFileSync(p, 'utf8')), job.caseName)
    console.log(JSON.stringify({ id: job.id, reply }))
  } catch (error) {
    console.log(JSON.stringify({ id: job.id, error: String(error.message || error), trace: error.calls }))
  }
}
