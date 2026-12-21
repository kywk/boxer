import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {parse,stringify} from 'yaml'
import {composition, changes} from './aggregate.ts'
import {drafts} from './drafts.ts'
import {read,save} from '../../manager-integration/protocol.js'

const template = parse(readFileSync(new URL('../../../lab/b2/gateway/kong.yaml',import.meta.url),'utf8')).routes[0]
const {plugins,...route} = template
const origin = 'https://manager.example/sales/'
const db = new Map()
function create(letter) {
  const instanceId = letter + '04296b1-b548-4854-8550-30c3317c3f07'
  const routeId = letter + '14296b1-b548-4854-8550-30c3317c3f07'
  const config = structuredClone(plugins[0].config)
  config.nodes[0].status = null
  config.plan = null
  const api = origin+'plugins/'+instanceId
  db.set(origin+'routes/'+routeId,{...route,id:routeId,name:route.name+'-'+letter})
  db.set(api,{id:instanceId,name:'boxer',route:{id:routeId},config,updated_at:1,tags:[letter]})
  return {api,context:{workspace:'sales',instanceId,routeId}}
}
const a = create('a'), b = create('b')
let patches = 0, code = 200, drift = false, capability = true, weak = false
globalThis.fetch = async (url,opts) => {
  assert.equal(opts.credentials,'include')
  assert.equal(opts.redirect,'error')
  const row = db.get(String(url))
  assert(row)
  if (opts.method === 'PATCH') {
    assert.equal(String(url),a.api)
    assert.equal(opts.headers['If-Match'],'"'+row.updated_at+'"')
    const body = JSON.parse(opts.body)
    assert.deepEqual(Object.keys(body),['config'])
    assert.deepEqual(body.config.services,plugins[0].config.services)
    patches++
    if (code !== 200) return new Response(null,{status:code})
    row.config = body.config
    row.updated_at++
    if (drift) row.tags.push('unexpected')
  } else assert.equal(opts.method ?? 'GET','GET')
  return Response.json(row,{headers:capability ? {'Boxer-Write':'conditional-patch',ETag:(weak?'W/':'')+'"'+row.updated_at+'"'} : {}})
}
const open = ({api,context}) => read(api,context,undefined,true)
const A = await open(a), B = await open(b)
const source = composition(A)
const original = composition(B)
const host = {source:original,writable:true,session:{text:original,update:()=>{}}}
drafts(host).save(original+'# B')
drafts(host).save(original)
assert.equal(drafts(host).read(),original)
assert.throws(()=>composition({...A,config:{...A.config,extra:null}}))
assert.throws(()=>composition({...A,route:{...A.route,methods:['POST']}}))
assert.throws(()=>changes(source,source.replace('/overview','/other')))
const {diff,nodes} = changes(source,source.replace('status: 200','status: 201'))
assert.deepEqual(diff,[{field:'result.status',before:200,after:201}])
// Exercise the generated proxy graph, including forward edges and omitted status.
const proxy = parse(readFileSync(new URL('../../../lab/b3/gateway/kong.yaml',import.meta.url),'utf8')).services[0].routes[0]
const c = create('c')
db.get(c.api).config = proxy.plugins[0].config
db.set(origin+'routes/'+c.context.routeId,{...proxy,id:c.context.routeId})
const C = await open(c)
const proxySource = composition(C)
const doc = parse(proxySource)
const {services,path,method,...rest} = C.config
assert.deepEqual(doc.spec,{endpoint:{path,method},...rest})
const price = doc.spec.nodes.find(n=>n.id==='price')
assert.equal(price.retry.maxAttempts,2)
price.retry.maxAttempts = 3
assert.throws(()=>changes(proxySource,stringify(doc)),/僅能回寫/)
const sample = structuredClone(C)
const call = sample.config.nodes.find(n=>n.id==='price')
for (const retry of [false,[],{}, {maxAttempts:null},{maxAttempts:0},{maxAttempts:1.5},{maxAttempts:4},
  ...[{backoffMs:-1},{backoffMs:10001},{backoffMs:0.5},{exponential:1},{jitter:'true'},{safe:0},{extra:null}]
    .map(fields=>({maxAttempts:2,...fields}))]) {
  call.retry = retry
  assert.throws(()=>composition(sample),/無法核對/)
}
sample.config.nodes.find(n=>n.id==='sanitize').retry = null
for (const retry of [{maxAttempts:1,backoffMs:0,safe:false},{maxAttempts:3,backoffMs:10000}]) {
  call.retry = {...retry,jitter:null}
  assert.deepEqual(parse(composition(sample)).spec.nodes.find(n=>n.id==='price').retry,retry)
}
call.method = 'POST'
assert.throws(()=>composition(sample),/無法核對/)
call.method = 'GET'
sample.config.nodes.find(n=>n.id==='sanitize').retry = {maxAttempts:2}
assert.throws(()=>composition(sample),/無法核對/)
assert.equal(C.writable,false)
await assert.rejects(save(c.api,C,nodes),/匯出/)
assert.throws(()=>composition({...C,config:{...C.config,upstream:'unknown'}}))
const cycle = structuredClone(C)
cycle.config.nodes.find(n=>n.id==='sanitize').after = ['receipt']
assert.throws(()=>composition(cycle))

// A different aggregate with two jq nodes and a response declared first.
const dynamic = structuredClone(A)
dynamic.config = {
  mode:'aggregate', services:plugins[0].config.services, method:null, upstream:null,
  path:'/other', timeoutMs:500, maxCalls:1, maxConcurrent:null,
  nodes:[
    {id:'reply',type:'response',inputs:{body:'last'},status:200,after:null},
    {id:'last',type:'jq',inputs:{x:'first'},jq:'.x',outputMode:'first',after:['first']},
    {id:'first',type:'jq',jq:'"2026-01-01"',outputMode:'array',timeoutMs:null},
  ],
}
dynamic.route.paths = ['~/other$']
const yaml = composition(dynamic)
const edited = parse(yaml)
edited.spec.nodes[0].status = 202
edited.spec.nodes[2].jq = 'true'
assert.deepEqual(changes(yaml,stringify(edited)).diff.map(d=>d.field),['reply.status','first.jq'])
edited.spec.nodes[1].after = []
assert.throws(()=>changes(yaml,stringify(edited)))
for (const invalid of [{maxCalls:31},{plan:'mixed'},{services:{a:null}},{services:{a:'https://x@host'}}]) {
  assert.throws(()=>composition({...dynamic,config:{...dynamic.config,...invalid}}))
}
await assert.rejects(save(a.api,A,nodes,undefined,()=>false),/授權/)
const forged = structuredClone(nodes)
forged[0].service = 'policy-api'
await assert.rejects(save(a.api,A,forged),/回寫/)
weak = true
assert.equal((await open(a)).writable,false)
await assert.rejects(save(a.api,A,nodes),/衝突/)
weak = false
await assert.rejects(save(a.api,await read(a.api,a.context),nodes),/匯出/)
const invalid = create('d')
db.get(invalid.api).config.nodes[0].unknown = null
const D = await open(invalid)
assert.equal(D.writable,false)
assert.throws(()=>composition(D))
await assert.rejects(save(invalid.api,D,nodes),/匯出/)
assert.equal(patches,0)
const saved = await save(a.api,A,nodes)
assert.equal(saved.config.nodes[3].status,201)
assert.equal(changes(composition(saved),source).diff[0].before,201)
await assert.rejects(save(a.api,A,nodes),/衝突/)
db.get(a.api).tags.push('external')
await assert.rejects(save(a.api,saved,nodes),/衝突/)
assert.equal(patches,1)
const latest = await open(a)
const next = plugins[0].config.nodes
for (code of [403,412]) await assert.rejects(save(a.api,latest,next),code===403?/權限/:/衝突/)
code = 200
drift = true
await assert.rejects(save(a.api,latest,next),/重讀不符/)
assert.deepEqual(await open(b),B)
assert.equal((await read(a.api,a.context)).writable,false)
capability = false
await assert.rejects(save(a.api,await open(a),next),/匯出/)
assert.equal(patches,4)
console.log('PASS B3 proxy export, dynamic aggregate, B2 A 200→201 readback, B cancel unchanged, drift, 403/412, export-only')

// The extra flow capability permits rewiring, never changing the HTTP calls.
const flow = parse(readFileSync(new URL('../../../lab/oss/flow.yaml',import.meta.url),'utf8')).routes[0]
const snapshot = {route:flow,routeId:flow.id,config:flow.plugins[0].config,flowEditing:true}
const initial = composition(snapshot)
const update = parse(initial)
const choose = update.spec.nodes.find(n=>n.id==='byTier')
choose.cases.guest = 'member.body'
const review = () => changes(initial,stringify(update),snapshot)
assert.deepEqual(review().diff.map(d=>d.field),['byTier.cases'])
assert.throws(()=>changes(initial,stringify(update)),/回寫/)
choose.cases.guest = 'isVip'
assert.throws(review,/無法核對/)
choose.cases.guest = 'missing'
assert.throws(review,/無法核對/)
delete choose.cases.guest
update.spec.nodes.push({type:'branch',id:'pick',jq:'true',then:'combine',else:'member.body'})
update.spec.nodes.find(n=>n.id==='result').inputs.body='pick'
assert.deepEqual(review().diff.map(d=>d.field),['result.inputs','pick'])
update.spec.nodes[0].path='/other'
assert.throws(review,/回寫/)
console.log('PASS flow capability, lazy-target cycles, missing refs, insert and rewire, frozen HTTP calls')
