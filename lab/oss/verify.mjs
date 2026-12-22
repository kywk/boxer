// Run on the isolated, freshly seeded demo only. Restore the original graph.
import assert from 'node:assert/strict'
import {setTimeout as wait} from 'node:timers/promises'
import {composition,changes} from '../../frontend/b1/manager/aggregate.ts'
import {aggregate,read,save,target,endpoint} from '../../frontend/manager-integration/protocol.js'
import {locale} from '../../frontend/b1/i18n/index.ts'

// Assertions match Traditional Chinese messages.
locale.value = 'zh-TW'

const origin = 'http://127.0.0.1:39102'
const api = origin + '/api'
const authorization = 'Basic '+Buffer.from('boxer:'+process.env.EDITOR_PASSWORD).toString('base64')
const request = fetch
assert.equal((await request(api+'/plugins')).status,401)
globalThis.fetch = (url, options={}) => {
  assert.equal(new URL(url).origin,origin)
  return request(url,{...options,headers:{authorization,origin,...options.headers}})
}
const plugins = (await (await fetch(api+'/plugins')).json()).data
const id = plugins.find(p=>p.config.path==='/customers/{id}/overview').id
const page = new URL(origin+'/plugins/boxer/'+id+'/edit')
const ctx = target(page,'/',true)
const url = endpoint({ADMIN_API_URL:api},page,ctx,true)
assert.equal(url.href,api+'/plugins/'+id)
const html = await (await fetch(page)).text()
const root = origin + html.match(/src="(\/boxer-manager-[^/]+\/)host.js\?oss"/)[1]
for(const path of ['host.js?oss','graph.js','protocol.js','editor/index.html','editor/engine/worker.js','editor/engine/boxer.wasm']){
  const r = await fetch(root+path)
  assert.equal(r.status,200)
  if(path.endsWith('wasm')) await WebAssembly.compileStreaming(r)
  else if(path.endsWith('html')) {
    for(const [,asset] of (await r.text()).matchAll(/(?:src|href)="(\.\/assets\/[^"]+)"/g))
      assert.equal((await fetch(new URL(asset,root+'editor/'))).status,200)
  } else assert.match(r.headers.get('content-type'),/javascript/)
}
const before = await read(url,ctx,undefined,true)
assert(before.writable)
const source = composition(before)
const proxy = plugins.find(p=>p.config.mode==='proxy')
const other = await read(api+'/plugins/'+proxy.id,{instanceId:proxy.id},undefined,true)
assert(!other.writable)
composition(other)
const config = aggregate(before.config)
const draft = source.replace('activePolicies:', 'demoPolicies:').replace('status: 200','status: 201')
const review = changes(source,draft)
assert.equal(review.diff.length,2)
const patch = async (body,headers={}) => (await fetch(url,{method:'PATCH',headers:{'Content-Type':'application/json','If-Match':before.etag,...headers},body:JSON.stringify({config:body})})).status
assert.equal(await patch(config,{origin:'http://invalid.test'}),403)
assert.equal(await patch(config,{'If-Match':''}),428)
assert.equal(await patch({...config,path:'/changed'}),422)
const invalid = structuredClone(config)
invalid.nodes.find(n=>n.type==='jq').jq='if'
assert.equal(await patch(invalid),422)
async function probe(status,key){
  for(let i=0;i<25;i++){
    const r=await request('http://127.0.0.1:39100/customers/C001/overview')
    const body=await r.json()
    if(r.status===status && body[key]?.[0]==='P001') return console.log(status,body)
    await wait(200)
  }
  assert.fail('Proxy response mismatch')
}
await probe(200,'activePolicies')
const after = await save(url,before,review.nodes)
try {
  await probe(201,'demoPolicies')
  assert.equal(await patch(config),412)
  await assert.rejects(save(url,before,review.nodes),/衝突/)
} finally {
  await save(url,after,config.nodes)
}
await probe(200,'activePolicies')
console.log('PASS',page.href)
