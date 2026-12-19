import assert from 'node:assert/strict'
import { accepts, channel, target, read } from './protocol.js'
const instanceId = 'a04296b1-b548-4854-8550-30c3317c3f07'
const routeId = 'd04296b1-b548-4854-8550-30c3317c3f07'
const origin = 'https://manager.example'
const peer = {}
const data = { channel, instanceId, type: 'ready' }
const event = { origin, source: peer, data }
assert(accepts(event, peer, origin, instanceId))
for (const other of [{origin:'null'}, {origin:origin+'.invalid'}, {source:{}},
  {data:{...data,channel:'v2'}}, {data:{...data,instanceId:routeId}}])
  assert(!accepts({...event,...other}, peer, origin, instanceId))
const path = origin + '/km/sales/plugins/boxer/' + instanceId
const context = target(new URL(path + '/update?routeId=' + routeId), '/km/')
assert.deepEqual(context, { workspace:'sales', instanceId, routeId })
for (const invalid of [path+'/new',path+'?routeId=bad',path+'?serviceId=x',path.replace('boxer','other')])
  assert.equal(target(new URL(invalid), '/km/'), undefined)
const plan = '{"planVersion":1,"flowId":"hello","revision":1,"steps":[],"response":{"status":200,"body":{"ok":true}}}'
const config = {plan,plan_hash:'0358f6cd96e5bb81b91b5e7149102cd951634d119e7db1b8da909264f178bec3'}
const plugin = {id:instanceId,name:'boxer',route:{id:routeId},config,updated_at:1}
let status = 200
let record = plugin
globalThis.fetch = async (_, opts) => {
  assert.equal(opts.method ?? 'GET','GET')
  return Response.json(record,{status})
}
const result = await read(path,context)
assert.equal(result.source,null)
assert.equal(result.writable,false)
for (const bad of [{id:routeId},{name:'other'},{route:{id:instanceId}},{config:{}},
  {config:{...config,plan:plan+' '}}]) {
  record = {...plugin,...bad}
  await assert.rejects(read(path,context))
}
for (status of [401,403]) await assert.rejects(read(path,context), /權限/)
console.log('PASS routing, origin, peer, instance, binding, hash, read-only, 401/403')
