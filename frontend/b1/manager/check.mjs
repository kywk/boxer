import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {parse} from 'yaml'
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
let patches = 0, code = 200, drift = false, capability = true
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
  return Response.json(row,{headers:capability ? {'Boxer-Write':'conditional-patch',ETag:'"'+row.updated_at+'"'} : {}})
}
const open = ({api,context}) => read(api,context,undefined,true)
const A = await open(a), B = await open(b)
const source = composition(A,template)
const original = composition(B,template)
const host = {source:original,writable:true,session:{text:original,update:()=>{}}}
drafts(host).save(original+'# B')
drafts(host).save(original)
assert.equal(drafts(host).read(),original)
assert.throws(()=>composition({...A,config:{...A.config,extra:null}},template))
assert.throws(()=>composition({...A,route:{...A.route,methods:['POST']}},template))
assert.throws(()=>changes(source,source.replace('/overview','/other')))
const {diff,nodes} = changes(source,source.replace('status: 200','status: 201'))
assert.deepEqual(diff,[{field:'result.status',before:200,after:201}])
const saved = await save(a.api,A,nodes)
assert.equal(saved.config.nodes[3].status,201)
assert.equal(changes(composition(saved,template),source).diff[0].before,201)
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
console.log('PASS B2 aggregate A 200→201 readback, B cancel unchanged, drift, 403/412, export-only')
