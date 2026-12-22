import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { mkdtempSync, rmSync, writeFileSync, readFileSync } from 'node:fs'
import { test } from 'node:test'
import { useDeployment } from './editor/useDeployment.ts'
import { drafts } from './manager/drafts.ts'
import { fileDraft, readLabFile, readYaml, restoreFile } from './prototype/localFile.ts'
import { inspect } from './prototype/document.ts'
import { useHistory } from './prototype/useHistory.ts'
import { simulate } from './prototype/trace.ts'
import { catalogs, locale, resolveLocale, t } from './i18n/index.ts'

// Existing assertions match Traditional Chinese messages. Locale-specific checks set their own locale.
locale.value = 'zh-TW'

test('語系 · 三份字典鍵值與占位符一致，且無空字串', () => {
  const placeholders = text => [...text.matchAll(/\{(\w+)\}/g)].map(m => m[1]).sort().join()
  const keys = Object.keys(catalogs.en).sort()
  for (const [id, catalog] of Object.entries(catalogs)) {
    assert.deepEqual(Object.keys(catalog).sort(), keys, id)
    for (const key of keys) {
      assert.ok(catalog[key].trim(), id + ' ' + key)
      assert.equal(placeholders(catalog[key]), placeholders(catalogs.en[key]), id + ' ' + key)
    }
  }
})

test('語系 · 偏好解析與切換後訊息', t2 => {
  t2.after(() => { locale.value = 'zh-TW' })
  assert.equal(resolveLocale(['zh-Hant-HK']), 'zh-TW')
  assert.equal(resolveLocale(['zh-TW']), 'zh-TW')
  assert.equal(resolveLocale(['zh-Hans-TW']), 'zh-CN')
  assert.equal(resolveLocale(['zh']), 'zh-CN')
  assert.equal(resolveLocale(['zh-SG']), 'zh-CN')
  assert.equal(resolveLocale(['fr', 'ja', 'zh-MO']), 'zh-TW')
  assert.equal(resolveLocale(['fr', '', null]), 'en')
  assert.equal(resolveLocale(['en-GB', 'zh-TW']), 'en')
  const broken = 'broken: ['
  locale.value = 'en'
  assert.match(inspect(broken).issue, /^Line 1, column \d+ · /)
  assert.equal(t('editor.copyCount', { count: 2 }), 'Copy 2')
  assert.equal(t('editor.copyCount'), 'Copy {count}')
  locale.value = 'zh-CN'
  assert.match(inspect(broken).issue, /^第 1 行，第 \d+ 列 · /)
  assert.throws(() => inspect('spec: {nodes: []}').graph.map('x', 'a', 'b'), /请输入合法字段名称/)
})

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

const graph = text => {
  const result = inspect(text)
  assert.equal(result.issue, '')
  return result.graph
}

test('清除與重接輸入，保留註解及其他連線', () => {
  const before = graph(source)
  let text = before.clear('compose')
  assert.equal(graph(text).problems.length, 2)
  for (const {key,from} of before.edges.filter(e=>e.to==='compose'))
    text = graph(text).map('compose',key,from+'.body')
  assert.equal(text,source)
})

test('空白流程建立 HTTP 和 jq、移動、對應、布局、改名與循環拒絕', () => {
  const empty = graph('spec: {nodes: []}')
  const p = {x:10,y:30}
  const call = empty.add('call',p)
  const jq = graph(call.text).add('jq',p)
  let text = graph(jq.text).set(call.id,'service','orders')
  text = graph(text).set(call.id,'headers',{'X-Test':'yes'})
  text = graph(text).map(jq.id,'input',call.id+'.body')
  text = graph(text).set(jq.id,'jq','.input | .'+call.id)
  const moved = graph(graph(text).move(new Map([[jq.id,{x:160,y:96}]])))
  assert.equal(moved.positions.get(jq.id).x,160)
  assert.deepEqual(graph(moved.layout(true)).nodes,moved.nodes)
  assert.throws(()=>moved.map(call.id,'loop',jq.id),/循環/)
  assert.throws(()=>moved.map(call.id,'loop','gone.body'),/不存在/)
  assert.throws(()=>moved.rename(call.id,jq.id),/唯一/)
  const preview = moved.rename(call.id,'fetch')
  assert.equal(preview.warnings.length,1)
  const after = graph(preview.text)
  assert.equal(after.nodes[1].inputs.input,'fetch.body')
  assert.equal(after.nodes[1].jq,moved.nodes[1].jq)
  assert.deepEqual(after.positions.get('fetch'),p)
  assert.deepEqual(after.problems,[])
  assert.equal(moved.nodes[0].id,call.id)
})

test('節點順序獨立，改名更新相依與樣板，保留字面文字', () => {
  const g = graph(`spec:
  nodes:
    - { id: out, type: response, inputs: {body: load}, dependsOn: [load] }
    - { id: load, type: call, service: load, method: GET, path: / }
template: "{{ load.body }}"
`)
  assert.deepEqual(g.order.map(n=>n.id),['load','out'])
  const renamed = g.rename('load','api')
  assert.match(renamed.text,/\{\{ api.body \}\}/)
  assert.deepEqual(graph(renamed.text).nodes[0].dependsOn,['api'])
  assert.equal(graph(renamed.text).nodes[1].service,'load')
})

test('YAML 錯誤有行列，修正後復原', () => {
  const broken = source + 'broken: ['
  assert.match(inspect(broken).issue, /第 \d+ 行，第 \d+ 欄/)
  assert.equal(inspect(broken).graph, undefined)
  assert.deepEqual(graph(broken + ']').nodes,graph(source).nodes)
})

test('Pin 與 503 重試順序、停用重試及平行起點', () => {
  const rows = simulate(graph(source),true,true)
  assert.equal(rows[0].duration, 0)
  assert.deepEqual(rows.slice(1,4).map(e => [e.start,e.label]), [[0,'✕ 503 #1'],[60,'等待'],[160,'✓ 200 #2']])
  const failed = simulate(graph(source),false,false)
  assert.equal(failed[0].start, failed[1].start)
  assert.equal(failed.at(-1).failed, true)
})

test('改名與選取一次復原、重做，分支清除重做且歷史不跨實例', () => {
  const a = useHistory(source)
  const b = useHistory(source)
  a.selected.value = 'compose'
  const {text} = graph(source).rename('compose','merge')
  a.record(text,'merge')
  assert.equal(b.history.value.length,0)
  assert.equal(b.source.value,source)
  a.travel(true)
  assert.equal(a.source.value,source)
  assert.equal(a.selected.value,'compose')
  a.travel(false)
  assert.equal(a.selected.value,'merge')
  assert.equal(graph(a.source.value).nodes.at(-1).inputs.body,'merge')
  a.travel(true)
  a.record(graph(source).layout(true))
  assert.equal(a.future.value.length,0)
})

test('複製子圖更新內部 Port，外部相依保留並提示失效', () => {
  const g = graph(source)
  const items = g.nodes.slice(1,3).map(node=>({node,p:g.positions.get(node.id)}))
  const copy = graph(g.paste(items).text)
  assert.deepEqual(copy.nodes.at(-1).inputs,{customer:'customer.body',policies:'policies_copy1.body'})
  assert.equal(graph(copy.remove('customer')).problems.some(p=>p.id==='compose_copy1'),true)
})

import { existsSync } from 'node:fs'
import { Worker } from 'node:worker_threads'
import { fixtures, sampleInputs } from './prototype/offline.ts'

const suite = readFileSync(new URL('./prototype/tests.yaml', import.meta.url),'utf8')
const env = readFileSync(new URL('./prototype/environment.yaml', import.meta.url),'utf8')
const caseName = 'active-only'
const { mocks } = fixtures(suite,caseName)
const inputs = graph(source).nodes.find(n=>n.type==='jq').inputs

test('Pin 固定首筆 Mock，解除後讀取新值，缺樣本拒絕載入',()=>{
  const edited = suite.replace('Alice','Bob')
  const pin = {name:caseName,id:'customer',samples:mocks.customer}
  const pinned = fixtures(edited,caseName,pin)
  assert.equal(sampleInputs(inputs,fixtures(pinned.text,caseName).mocks).customer.name,'Alice')
  assert.equal(sampleInputs(inputs,fixtures(edited,caseName).mocks).customer.name,'Bob')
  assert.throws(()=>sampleInputs(inputs,{}))
  assert.throws(()=>fixtures(edited,'missing'))
})

const assets = new URL(process.env.BOXER_CLI ? './editor/dist/engine/' : './public/engine/', import.meta.url)
const wasm = new URL('boxer.wasm', assets)
const worker = new URL('worker.js', assets)
function execute(request) {
  return new Promise((resolve,reject)=>{
    const thread = new Worker(`
      const {parentPort,workerData}=require('node:worker_threads')
      globalThis.self=globalThis
      self.postMessage=value=>parentPort.postMessage(value)
      ${readFileSync(worker,'utf8')}
      self.onmessage({data:workerData})
    `,{eval:true,workerData:{request,wasm:readFileSync(wasm)}})
    thread.once('error',reject)
    thread.once('message',({value,error})=>{
      thread.terminate()
      if (error) reject(Error(error))
      else resolve(value)
    })
  })
}
test('離線 WASM · active-only 回應、全套斷言及 jq', {
  skip: !existsSync(wasm) && '需先建置 engine', timeout:15000
},async()=>{
  const request={op:'simulate',flow:source,env,suite}
  const body={id:'C001',name:'Alice',activePolicies:['P001']}
  assert.deepEqual(await execute({...request,caseName}),{status:200,headers:{'Content-Type':'application/json'},body})
  assert.deepEqual(await execute(request),{passed:1})
  const mismatch={...request,suite:suite.replace('Alice','Bob')}
  assert.equal((await execute({...mismatch,caseName})).body.name,'Bob')
  await assert.rejects(execute(mismatch))
  const jq={op:'jq',filter:graph(source).nodes.find(n=>n.type==='jq').jq,input:sampleInputs(inputs,mocks),mode:'single'}
  assert.deepEqual(await execute(jq),body)
  await assert.rejects(execute({...jq,filter:'['}))
})

test('本機 YAML 匯入保留註解和換行，拒絕非 Boxer 文件與無效編碼', async () => {
  const text = source.replaceAll('\n', '\r\n')
  const file = await readYaml(new File([text], '測試.YML'))
  assert.equal(file.text, text)
  assert.equal(file.graph.name, 'customer-overview')
  await assert.rejects(readYaml(new File([source], 'a.txt')), /請選擇/)
  await assert.rejects(readYaml(new File([' '], 'a.yaml')), /沒有內容/)
  await assert.rejects(readYaml(new File(['name: a'], 'a.yml')), /spec.nodes/)
  await assert.rejects(readYaml(new File(['broken: ['], 'a.yaml')), /第 1 行/)
  await assert.rejects(readYaml(new File([Uint8Array.of(255)], 'a.yaml')), TypeError)
})

test('本機復原保留檔名、錯誤原文與未匯出狀態，舊草稿採保守判斷', () => {
  const text = source + 'broken: ['
  for (const dirty of [true, false]) {
    assert.deepEqual(restoreFile(fileDraft('客戶.yml', text, dirty), source),
      { name: '客戶.yml', text, dirty })
  }
  assert.equal(restoreFile(source, source).dirty, false)
  assert.deepEqual(restoreFile(text, source), { name: 'composition.yaml', text, dirty: true })
})

import { effectScope, nextTick } from 'vue'
import { useFileDraft } from './prototype/useFileDraft.ts'
import { useSelection } from './prototype/useSelection.ts'
import { useSimulationTrace } from './prototype/useSimulationTrace.ts'

function editorScope(t) {
  const scope = effectScope()
  globalThis.window = Object.assign(new EventTarget(), { confirm: () => false })
  t.after(() => {
    scope.stop()
    delete globalThis.window
  })
  return scope
}

test('新匯入優先，同原文換檔仍更新草稿，卸載後忽略未完成匯入', async t => {
  const scope = editorScope(t)
  const session = { text: source, update() {} }
  const draft = scope.run(() => useFileDraft({ id: 'local', source, writable: true, session }))
  const slow = Promise.withResolvers()
  const file = { name: 'slow.yaml', size: 1, arrayBuffer: () => slow.promise }
  const pending = draft.importFile(file)
  const text = source + '# new'
  await draft.importFile(new File([text], 'new.yaml'))
  slow.resolve(new TextEncoder().encode(source))
  await pending
  assert.equal(draft.source.value, text)
  assert.equal(draft.filename.value, 'new.yaml')
  await draft.importFile(new File([text], 'copy.yaml'))
  assert.deepEqual(restoreFile(session.text, source), { name: 'copy.yaml', text, dirty: false })
  const late = draft.importFile(file)
  scope.stop()
  await late
  assert.equal(draft.fileVersion.value, 2)
})

test('儲存失敗與未匯出各自觸發離開警告，錯誤原文保留有效畫布並可重開', async t => {
  const scope = editorScope(t)
  let failed = true
  const session = { text: source, update() { if (failed) throw Error('full') } }
  const open = () => scope.run(() => useFileDraft({ id: 'local', source, writable: true, session }))
  const draft = open()
  const warned = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }))
  draft.save()
  await nextTick()
  assert.equal(draft.dirty.value, false)
  assert.equal(draft.canLeave(), false)
  assert.ok(warned())
  failed = false
  draft.save()
  await nextTick()
  assert.ok(draft.canLeave())
  assert.ok(!warned())
  const valid = source.replace('customer-overview', 'edited')
  draft.change(valid)
  await nextTick()
  const broken = valid + 'bad: ['
  draft.change(broken)
  await nextTick()
  assert.equal(draft.valid.value, valid)
  assert.equal(draft.graph.value.name, 'edited')
  assert.ok(warned())
  draft.cancel()
  assert.equal(draft.source.value, broken)
  const reopened = open()
  assert.equal(reopened.source.value, broken)
  assert.ok(reopened.locked.value && reopened.dirty.value)
  draft.change(draft.valid.value, undefined, true)
  await nextTick()
  assert.ok(!draft.locked.value)
  scope.stop()
  assert.ok(!warned())
})

test('Manager 實例各自儲存，復原同步選取和追蹤有效性', async t => {
  const scope = editorScope(t)
  const open = () => scope.run(() => {
    const session = { text: source, update() {} }
    const draft = useFileDraft({ id: 'managed', source, writable: true, session })
    const selection = useSelection(draft.graph, draft.selected, draft.locked, draft.change)
    const trace = useSimulationTrace(draft.graph, draft.blocked, () => draft.current.value.issue)
    return { session, draft, selection, trace }
  })
  const { draft, selection, trace, session } = open()
  const other = open()
  trace.breakpoint.value = 'policies'
  assert.equal(trace.run(false), 'policies')
  assert.equal(trace.cursor.value, 1)
  const copy = selection.duplicate()
  await nextTick()
  assert.ok(copy)
  assert.equal(selection.node.value.id, copy)
  assert.ok(trace.stale.value)
  assert.deepEqual(trace.status.value, {})
  assert.equal(session.text, draft.source.value)
  assert.notEqual(session.text, source)
  assert.equal(other.session.text, source)
  assert.equal(other.selection.clipboard.value.length, 0)
  assert.equal(other.trace.events.value.length, 0)
  assert.equal(other.draft.selected.value, 'compose')
  draft.travel(true)
  await nextTick()
  assert.equal(selection.node.value.id, 'compose')
  assert.equal(session.text, source)
  assert.ok(!trace.stale.value)
  assert.ok(trace.status.value.policies)
})

const routing = `spec:
  nodes:
    - {id: a, type: call, service: test, method: GET, path: /a}
    - {id: b, type: call, service: test, method: GET, path: /b}
    - {id: pick, type: branch, jq: .vip, inputs: {vip: request.body}, then: a.body, else: b.body}
    - {id: kind, type: switch, jq: .v, inputs: {v: request.body}, cases: {a: pick}, else: a.body}
    - {id: join, type: merge, mode: object, branches: [kind, pick]}
    - {id: result, type: response, inputs: {body: join}}`

test('條件來源、合併與循環檢查',()=>{
  const g=graph(routing)
  assert.deepEqual(g.problems,[])
  assert.equal(g.edges.filter(e=>e.control).length,4)
  assert.throws(()=>g.connectTarget('pick',0,'join'),/循環/)
  assert.equal(graph(g.connectTarget('kind',1,'b.body')).nodes[3].else,'b.body')
  assert.equal(graph(g.clear('join')).nodes[4].branches.length,2)
  const named=graph(g.mergeMode(g.nodes[4],'named'))
  assert.deepEqual(named.nodes[4].inputs,{item1:'kind',item2:'pick'})
  assert.deepEqual(graph(named.mergeMode(named.nodes[4],'array')).nodes[4].branches,['kind','pick'])
})

test('控制節點改名與貼上保留條件引用',()=>{
  const g=graph(routing)
  const renamed=graph(g.rename('a','customer').text)
  assert.equal(renamed.nodes[2].then,'customer.body')
  assert.deepEqual(renamed.nodes[3].cases,{a:'pick'})
  assert.equal(renamed.nodes[3].else,'customer.body')
  const copied=graph(g.paste(g.nodes.map(node=>({node,p:g.positions.get(node.id)}))).text)
  assert.equal(copied.nodes[8].then,'a_copy1.body')
  assert.equal(copied.nodes[9].cases.a,'pick_copy1')
  assert.deepEqual(copied.nodes[10].branches,['kind_copy1','pick_copy1'])
})

test('優惠分流 · 由 Kong 還原流程，四個案例只執行命中呼叫', {
  skip: !existsSync(wasm) && '需先建置 engine', timeout:15000
},async()=>{
  const {parse} = await import('yaml')
  const {composition} = await import('./manager/aggregate.ts')
  const file = path => readFileSync(new URL(path,import.meta.url),'utf8')
  const route = parse(file('../../lab/oss/flow.yaml')).routes[0]
  const flow = composition({route,routeId:route.id,config:route.plugins[0].config})
  const env = file('./prototype/offer-environment.yaml')
  const suite = file('./prototype/offers.yaml')
  const {mocks,request} = fixtures(suite,'guest')
  assert.deepEqual(sampleInputs({tier:'request.path.tier'},mocks,'/offers/{tier}',request.path),{tier:'guest'})
  assert.deepEqual(await execute({op:'simulate',flow,env,suite}),{passed:4})
})

test('離線 Editor · 同名檔案依專案與部署路徑隔離', () => {
  const data = new Map()
  const store = { getItem: k => data.get(k), setItem: (k,v) => data.set(k,v) }
  const open = (name, directory) => drafts({ id:'local', name, directory, source, writable:true }, store)
  const saved = fileDraft('flow.yaml', source + '# A', true)
  open('A', '/one/').save(saved)
  assert.equal(open('B', '/one/').read(), source)
  assert.equal(open('A', '/two/').read(), source)
  assert.equal(open('local').read(), source)
  assert.equal(open('A', '/one/').read(), saved)
})

test('離線 Editor · 三檔匯入與 jq 修改後以發行包 WASM 對照 CLI', {
  skip: !process.env.BOXER_CLI && '指定 BOXER_CLI 並先建置 build:editor',
}, async t => {
  const dir = mkdtempSync(join(tmpdir(), 'editor-'))
  t.after(() => rmSync(dir, {recursive:true, force:true}))
  const edited = source.replace('name: .customer.name', 'name: (.customer.name | ascii_upcase)')
  const flow = (await readYaml(new File([edited], 'flow.yaml'))).text
  const environment = await readLabFile(new File([env], 'env.yaml'), 'Environment')
  const tests = await readLabFile(new File([suite.replace('name: Alice\n', 'name: ALICE\n')], 'tests.yaml'), 'TestSuite')
  await assert.rejects(readLabFile(new File([env], 'tests.yaml'), 'TestSuite'))
  const request = { op:'simulate', flow, env:environment.text, suite:tests.text }
  for (const key of ['flow','env','suite']) writeFileSync(join(dir,key+'.yaml'), request[key])
  const args = ['flow.yaml','--env','env.yaml','--suite','suite.yaml']
  const cli = (...argv) => execFileSync(process.env.BOXER_CLI, argv, {cwd:dir, encoding:'utf8'})
  const reply = await execute({...request, caseName:tests.firstCase})
  assert.equal(reply.body.name, 'ALICE')
  assert.deepEqual(reply, JSON.parse(cli('simulate', ...args, '--case', tests.firstCase)))
  assert.deepEqual(await execute(request), {passed:1})
  assert.match(cli('test', ...args), /^1 mock cases passed/)
})

test('部署查證僅接受目前 Route 的作業，送出後等待查證結果', async () => {
  const binding = { targetId:'t', flowId:'f', instanceId:'i', routeId:'r' }
  const path = '/w/deployments/job'
  const job = { ...binding, deploymentId:'job', status:'UNKNOWN', actions:['reconcile'] }
  const deployment = useDeployment(async (url, body) => {
    if (url === path) return job
    assert.equal(url, path + '/reconcile')
    assert.deepEqual(body, { reason:'確認' })
    return { deploymentId:'job', status:'UNKNOWN' }
  }, '/w')
  await assert.rejects(deployment.refresh({...binding, routeId:'other'}, 'job'), /不符/)
  await deployment.refresh(binding, 'job')
  assert.deepEqual(deployment.job.value.actions, ['reconcile'])
  await deployment.reconcile(binding, 'job', '確認')
  assert.equal(deployment.job.value.actions, undefined)
  assert.ok(deployment.locked.value)
})
