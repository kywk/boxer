// Run from the acceptance directory. Use --write only on an idle demo.
import assert from 'node:assert/strict'
import {execFileSync} from 'node:child_process'
import {setTimeout as wait} from 'node:timers/promises'
import {composition, changes} from '../../frontend/b1/manager/aggregate.ts'
import {aggregate,read,save} from '../../frontend/manager-integration/protocol.js'
import {locale} from '../../frontend/b1/i18n/index.ts'

// Assertions match Traditional Chinese messages.
locale.value = 'zh-TW'

const origin = 'http://127.0.0.1:39102'
const instanceId = '892c86f5-fef1-45fe-acf4-5ffb1db7f0d5'
const url = origin+'/api/plugins/'+instanceId
const proxy = 'http://127.0.0.1:39100/offers/'
const request = fetch
globalThis.fetch = (target, opts={})=>{
  assert.equal(new URL(target).origin, origin)
  const authorization='Basic '+Buffer.from('boxer:'+process.env.EDITOR_PASSWORD).toString('base64')
  return request(target,{...opts,headers:{authorization,origin,...opts.headers}})
}
const snapshot = await read(url,{workspace:'default',instanceId},undefined,true)
assert.equal(snapshot.route.name,'offer-selection')
assert.equal(snapshot.flowEditing,true)
const source = composition(snapshot)
const counts = () => JSON.parse(execFileSync('docker',['compose','exec','-T','kong','resty','-e',
  'print(require("resty.http").new():request_uri("http://127.0.0.1:9104/discount/counts").body)'],{encoding:'utf8'}))
let previous=counts()
for (const [tier,selected,percent] of [['vip','vip',25],['business','business',15],['member','member',10],['guest','standard',0]]) {
  const r=await request(proxy+tier)
  assert.equal(r.status,200)
  assert.deepEqual(await r.json(),{tier,offer:{source:selected,percent}})
  const next=counts()
  assert.deepEqual(next,{...previous,[selected]:previous[selected]+1})
  previous=next
  console.log(tier,'→',selected,'one call')
}
if(process.argv.includes('--write')){
  const config = aggregate(snapshot.config)
  const draft = source.replace('.tier == \\"vip\\"','.tier == \\"guest\\"')
  const review = changes(source,draft,snapshot)
  assert.deepEqual(review.diff.map(row=>row.field),['isVip.jq'])
  const probe = async expected=>{
    for(let i=0;i<30;i++){
      const body=await (await request(proxy+'guest')).json()
      if(body.offer?.source===expected) return
      await wait(200)
    }
    assert.fail('Unexpected guest offer')
  }
  const updated=await save(url,snapshot,review.nodes)
  try {
    await probe('vip')
    await assert.rejects(save(url,snapshot,review.nodes),/衝突/)
  } finally {
    await save(url,updated,config.nodes)
  }
  await probe('standard')
  console.log('PASS conditional write, conflict and restore')
  const fresh = await read(url,{workspace:'default',instanceId},undefined,true)
  assert.deepEqual(aggregate(fresh.config),config)
  const nodes = structuredClone(config.nodes)
  nodes.push({id:'previewGuest',type:'branch',inputs:{tier:'request.path.tier'},
    jq:'.tier == "guest"',then:'business.body',else:'isVip'})
  nodes.find(n=>n.id==='combine').inputs.offer='previewGuest'
  const inserted = await save(url,fresh,nodes)
  try {
    assert.match(composition(inserted),/previewGuest/)
    await probe('business')
  } finally {
    await save(url,inserted,config.nodes)
  }
  await probe('standard')
  console.log('PASS insert, rewire, reopen, remove and restore')
}
