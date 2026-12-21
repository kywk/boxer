import assert from 'node:assert/strict'
import { mount } from './managed.js'

const script = new URL('https://gui.example/km/bundle/managed.js?enterprise,sales,w1,t1')
const a = 'a04296b1-b548-4854-8550-30c3317c3f07'
const b = 'b04296b1-b548-4854-8550-30c3317c3f07'
const route = 'd04296b1-b548-4854-8550-30c3317c3f07'
const plugins = script.origin + '/km/sales/plugins/boxer/'
const source = plugins + b + '/update?routeId=' + route
const storage = new Map()
let sync, button, opened, back, resolveA, signalA
globalThis.window = {
  K_CONFIG: { ADMIN_API_URL: script.origin + '/api' },
  addEventListener(type) { assert.notEqual(type, 'message') },
}
window.top = window
globalThis.setInterval = fn => { sync = fn }
globalThis.sessionStorage = { getItem:key => storage.get(key), setItem:(key,value) => storage.set(key,value) }
globalThis.document = {
  body: { append(el) { button = el } },
  createElement() { return { style:{}, remove() { button = undefined }, click() { opened = this.href } } },
  querySelector() { return { prepend(el) { back = el.href } } },
}
const requests = []
globalThis.fetch = async (url, options) => {
  requests.push([url.pathname, options.method ?? 'GET'])
  const id = url.pathname.split('/').pop()
  if (id === a) {
    signalA = options.signal
    await new Promise(resolve => { resolveA = resolve })
  }
  return Response.json({ name:'boxer', id, updated_at:1, route:{ id:route } })
}
globalThis.location = new URL(plugins + a)
mount(script)
const late = button.onclick()
globalThis.location = new URL(source + '&targetId=evil&returnUrl=https://evil.example')
sync()
assert(signalA.aborted)
resolveA()
await late
assert.equal(opened, undefined)
await button.onclick()
assert.deepEqual(requests, [a,b].map(id => ['/api/sales/plugins/' + id, 'GET']))
assert.equal(opened, script.origin + '/km/bundle/editor/index.html?mode=managed&workspaceId=w1&targetId=t1&instanceId=' + b + '&routeId=' + route)
globalThis.location = new URL(opened)
mount(script)
assert.equal(back, source)
back = undefined
for (const bad of [source.replace(b,a), source.replace(script.origin,'https://evil.example')]) {
  storage.set(opened, bad)
  mount(script)
  assert.equal(back, undefined)
}
console.log('PASS managed switch, GET only, scoped launch and return')
