import assert from 'node:assert/strict'
import { management, segment } from '../b1/editor/management.ts'
import { mount } from './managed.js'

const script = new URL('https://gui.example/km/bundle/managed.js?enterprise,sales,w1,t1')
const a = 'a04296b1-b548-4854-8550-30c3317c3f07'
const b = 'b04296b1-b548-4854-8550-30c3317c3f07'
const route = 'd04296b1-b548-4854-8550-30c3317c3f07'
const plugins = script.origin + '/km/sales/plugins/boxer/'
const source = plugins + b + '/update?routeId=' + route
let sync, link, focus, resolveA, signalA
globalThis.window = {
  K_CONFIG: { ADMIN_API_URL: script.origin + '/api' },
  addEventListener(type, handler) {
    assert.notEqual(type, 'message')
    if (type === 'focus') focus = handler
  },
}
window.top = window
globalThis.setInterval = fn => { sync = fn }
globalThis.document = {
  body: { append(el) { link = el } },
  createElement(tag) {
    return { tag, style:{}, remove() { link = undefined } }
  },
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
globalThis.location = new URL(source + '&targetId=evil&returnUrl=https://evil.example')
await sync()
assert(signalA.aborted)
resolveA()
await new Promise(resolve => setImmediate(resolve))
assert.equal(link.tag, 'a')
assert.equal(link.target, '_blank')
assert.equal(link.rel, 'noopener noreferrer')
const opened = new URL(link.href)
assert.equal(opened.pathname, '/km/bundle/editor/index.html')
assert.equal(opened.origin, script.origin)
assert.deepEqual(Object.fromEntries(opened.searchParams), {
  mode:'managed', from:'manager', workspaceId:'w1', targetId:'t1', instanceId:b, routeId:route,
})
await focus()
assert.deepEqual(requests, [a,b,b].map(id => ['/api/sales/plugins/' + id, 'GET']))

const { workspaceId, targetId, instanceId, routeId } = Object.fromEntries(opened.searchParams)
const root = '/api/v2/workspaces/w1'
const paths = []
globalThis.fetch = async (path, options) => {
  paths.push([options.method, path])
  const draft = path.endsWith('/draft')
  return Response.json(draft
    ? { sourceYaml:'B', draftVersion:'v1', baseRevision:'r1', diagnostics:[] }
    : { targetId:'t1', instanceId:b, routeId:route, flowId:'flow-b', baseline:'base' },
    { headers: { ETag: draft ? '"v1"' : '"base"' } })
}
const api = management()
const open = id => api.openInstance('/' + segment(workspaceId), targetId, instanceId, id)
await assert.rejects(open(a), /Route/)
assert.equal((await open(routeId)).draft.sourceYaml, 'B')
const instancePath = root + '/targets/t1/instances/' + b
assert.deepEqual(paths, [['GET',instancePath], ['GET',instancePath], ['GET',root + '/flows/flow-b/draft']])
console.log('PASS Manager switch, new tab, focus refresh and v2 draft isolation')
