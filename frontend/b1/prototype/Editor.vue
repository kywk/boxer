<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, shallowRef, useTemplateRef, watch } from 'vue'
import { fileDraft, readYaml, restoreFile } from './localFile'
import { drafts } from '../manager/drafts'
import type { Host } from '../manager/hosts'
import Inspector from './Inspector.vue'
import { inspect, library, type Kind, type Step, type Point } from './document'
import { useHistory } from './useHistory'
import { simulate } from './trace'
import OfflineLab from './OfflineLab.vue'
import Flow from './Flow.vue'

const { host } = defineProps<{ host: Host }>()
const storage = drafts(host)
const saved = shallowRef('本機草稿')
const local = host.id === 'local'
const picker = useTemplateRef<HTMLInputElement>('picker')
const filename = shallowRef('composition.yaml')
const initial = shallowRef(host.source!)
const baseline = shallowRef<string>()
try {
  const raw = storage.read() ?? host.source!
  if (local) {
    const file = restoreFile(raw, host.source!)
    filename.value = file.name
    initial.value = file.text
    if (!file.dirty) baseline.value = file.text
  } else initial.value = raw
} catch { saved.value = '讀取失敗' }
const { source, selected, history, future, record, travel } = useHistory(initial.value)
const dirty = computed(() => local && source.value !== baseline.value)
const saveFailed = shallowRef(false)
const atRisk = computed(() => local && (dirty.value || saveFailed.value))
function canLeave() {
  return !atRisk.value || window.confirm('目前的變更尚未匯出或草稿儲存失敗。確定要繼續嗎？')
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  event.preventDefault()
  event.returnValue = true
}
watch(atRisk, active => {
  if (active) window.addEventListener('beforeunload', beforeUnload)
  else window.removeEventListener('beforeunload', beforeUnload)
}, { immediate: true })
const fileVersion = shallowRef(0)
let request = 0
onBeforeUnmount(() => {
  request++
  window.removeEventListener('beforeunload', beforeUnload)
})
const valid = shallowRef(host.source!)
const current = computed(() => inspect(source.value))
const graph = computed(() => current.value.graph ?? inspect(valid.value).graph ?? inspect('spec: {nodes: []}').graph!)
const locked = computed(() => !host.writable || !!current.value.issue)
const blocked = computed(() => !!current.value.issue || graph.value.problems.length > 0)
const view = shallowRef(current.value.issue ? 'Split' : 'Flow')
if (current.value.graph) valid.value = initial.value
selected.value = graph.value.nodes.find(n=>n.type==='jq')?.id ?? graph.value.nodes[0]?.id ?? ''
const node = computed(()=>graph.value.nodes.find(n=>n.id===selected.value))
const calls = computed(()=>graph.value.nodes.filter(n=>n.type==='call'))
const lab = useTemplateRef('lab')
const breakpoint = shallowRef('')
const flow = useTemplateRef('flow')
const panel = useTemplateRef('panel')
const query = shallowRef('')
function change(text:string,id=selected.value,raw=false) {
  if (host.writable && (raw || !locked.value)) record(text,id)
}
function commands() {
  query.value=''
  panel.value?.showModal()
}
function shortcut(e:KeyboardEvent) {
  if (!(e.ctrlKey||e.metaKey) || (e.target as HTMLElement).matches('input,textarea,select')) return
  const k=e.key.toLowerCase()
  if (k==='k') commands()
  else if (k==='z') travel(!e.shiftKey)
  else if (k==='d') duplicate()
  else if (k==='c' && !window.getSelection()?.toString()) copyNodes()
  else if (k==='v' && clipboard.value.length) pasteNodes()
  else return
  e.preventDefault()
}
const marks = shallowRef<string[]>([])
const clipboard = shallowRef<{node:Step,p:Point}[]>([])
function toggle(id:string) {
  marks.value=marks.value.includes(id)?marks.value.filter(key=>key!==id):[...marks.value,id]
}
function copyNodes() {
  const ids=marks.value.length?marks.value:[selected.value]
  clipboard.value=graph.value.nodes.filter(n=>ids.includes(n.id)).map(node=>({node,p:graph.value.positions.get(node.id)!}))
}
function pasteNodes() {
  if (locked.value || !clipboard.value.length) return
  const {text,ids}=graph.value.paste(clipboard.value)
  change(text,ids[0])
  marks.value=[]
  nextTick(()=>flow.value?.reveal(ids[0]))
}
function duplicate() {
  if (locked.value) return
  copyNodes()
  pasteNodes()
}
function layout(vertical:boolean) {
  change(graph.value.layout(vertical))
  nextTick(()=>flow.value?.fit())
}
async function importFile() {
  const input = picker.value
  const file = input?.files?.[0]
  if (!local || !host.writable || !input || !file) return
  input.value = ''
  const token = ++request
  try {
    const { text, graph } = await readYaml(file)
    if (token !== request || !canLeave()) return
    fileVersion.value++
    filename.value = file.name
    initial.value = baseline.value = text
    history.value = []
    future.value = []
    pinned.value = false
    retry.value = true
    cursor.value = -1
    marks.value = []
    clipboard.value = []
    events.value = []
    breakpoint.value = ''
    note.value = ''
    selected.value = graph.nodes.find(n => n.type === 'jq')?.id ?? graph.nodes[0]?.id ?? ''
    if (source.value === text) save()
    else source.value = text
  } catch (error) {
    if (token === request) note.value = '匯入失敗，請確認為 UTF-8 Boxer YAML。' + String(error)
  }
}
function download() {
  const a=document.createElement('a')
  a.href=URL.createObjectURL(new Blob([source.value],{type:'application/yaml'}))
  a.download=filename.value
  a.click()
  if (local) {
    baseline.value = source.value
    save()
  }
  setTimeout(()=>URL.revokeObjectURL(a.href),1000)
}
const actions=computed(()=>[
  ...Object.keys(library).map(k=>({label:'新增 '+(k==='call'?'HTTP Call':k),disabled:locked.value,run:()=>{
    view.value='Flow'
    flow.value?.add(k as Kind)
  }})),
  ...graph.value.nodes.map(n=>({label:'選取 '+n.id,disabled:false,run:()=>{focusNode(n.id);flow.value?.reveal(n.id)}})),
  {label:'左右布局',disabled:locked.value,run:()=>layout(false)},
  {label:'上下布局',disabled:locked.value,run:()=>layout(true)},
  {label:'驗證',disabled:false,run:()=>{if(blocked.value) locate();else note.value='✓ 通過畫布檢查'}},
  {label:'Run TestSuite',disabled:blocked.value,run:()=>lab.value?.runSuite()},
  ...(local ? [{label:'匯入 YAML',disabled:!host.writable,run:()=>picker.value?.click()}] : []),
  {label:'匯出 YAML',disabled:!local && blocked.value,run:download},
].filter(a=>a.label.toLowerCase().includes(query.value.toLowerCase())))
const code = useTemplateRef<HTMLTextAreaElement>('code')
const pinned = shallowRef(false)
const retry = shallowRef(true)
const showPanel = shallowRef(true)
const showTrace = shallowRef(true)
const note = shallowRef('')
const events = shallowRef<ReturnType<typeof simulate>>([])
const scale = computed(()=>Math.max(1,...events.value.map(e=>e.start+e.duration))/100)
const cursor = shallowRef(-1)
const signature = computed(() => JSON.stringify([current.value.issue,graph.value.semantics, pinned.value, retry.value]))
const lastRun = shallowRef('')
const stale = computed(() => !!events.value.length && signature.value !== lastRun.value)
const status = computed(() => {
  const result: Record<string,string> = Object.create(null)
  for (const row of events.value) result[row.node] = '示範 · ' + row.label + ' · ' + row.duration + ' ms'
  return stale.value ? {} : result
})
function save() {
  try {
    storage.save(local ? fileDraft(filename.value, source.value, dirty.value) : source.value)
    saved.value = '已存本機'
    saveFailed.value = false
  } catch {
    saved.value = '儲存失敗，請重試'
    saveFailed.value = true
  }
}
watch(source, () => {
  if (current.value.graph) valid.value = source.value
  note.value = ''
  save()
  marks.value=marks.value.filter(id=>graph.value.positions.has(id))
  if (!graph.value.positions.has(breakpoint.value)) breakpoint.value=""
  if (!node.value) selected.value=graph.value.nodes[0]?.id ?? ''
  if (current.value.issue && view.value==='Flow') view.value='Split'
})
async function locate(field='id',focus=true) {
  if (view.value === 'Flow') view.value = 'Split'
  await nextTick()
  const pos = current.value.issue ? current.value.offset : graph.value.offset(selected.value,field)
  if (focus) code.value?.focus()
  if (code.value) code.value.scrollTop=Math.max(0,(source.value.slice(0,pos).split('\n').length-4)*20.8)
  code.value?.setSelectionRange(pos, pos + 1)
}
function focusNode(id: string) {
  selected.value = id
  if (view.value==='Split' && !current.value.issue) locate('id',false)
  cursor.value = events.value.findIndex(e => e.node === id)
  showPanel.value = true
}
function run(step: boolean) {
  if (blocked.value) return
  const all = simulate(graph.value,pinned.value, retry.value)
  const start = stale.value || events.value.length >= all.length ? 0 : events.value.length
  const stop = all.findIndex((row,i)=>i>=start && row.node===breakpoint.value)
  events.value = all.slice(0,step ? start+1 : stop<0 ? all.length : stop+1)
  if (!events.value.length) return
  lastRun.value = signature.value
  showTrace.value = true
  cursor.value = events.value.length - 1
  selected.value = events.value[cursor.value]!.node
  flow.value?.reveal(selected.value)
}
function cancel() {
  if (canLeave()) change(initial.value,undefined,true)
}
</script>

<template>
  <div class="editor" tabindex="0" @keydown="shortcut">
    <OfflineLab ref="lab" :source="source" :composition="graph.name" :node="node" :calls="calls" :locked="locked" :blocked="blocked"
      @apply="change(graph.set(selected,'jq',$event))"/>
    <dialog ref="panel" @click.self="panel?.close()">
      <div class="heading"><b>命令面板</b><button @click="panel?.close()">關閉</button></div>
      <input autofocus v-model="query" placeholder="搜尋節點或命令" aria-label="搜尋節點或命令">
      <button v-for="a in actions" :disabled="a.disabled" :key="a.label" @click="panel?.close();a.run()">{{ a.label }}</button>
    </dialog>
    <nav aria-label="編輯器工具列">
      <div class="identity">
        <b :title="graph.name">{{ graph.name }}</b>
        <small :class="{ bad: saveFailed }">Sandbox · {{ host.writable ? saved : '唯讀 · 無修改權限' }}</small>
      </div>
      <div v-if="local" class="file-actions" role="group" aria-label="本機檔案">
        <input ref="picker" hidden type="file" accept=".yaml,.yml" aria-label="選擇 YAML 檔案" @change="importFile">
        <button @click="picker?.click()">匯入 YAML</button>
        <button title="下載目前原文，包含尚未修正的錯誤" @click="download">匯出 YAML</button>
        <div class="identity" role="status">
          <b :title="filename">{{ filename }}</b>
          <small :class="{ bad: dirty }">{{ dirty ? '變更尚未匯出' : '不會寫回原檔' }}</small>
        </div>
      </div>
      <span class="fill"></span>
      <div class="tabs" role="group" aria-label="編輯檢視">
        <button v-for="tab in ['Flow','Split','YAML']" :key="tab" :aria-pressed="view === tab" @click="view = tab">{{ tab }}</button>
      </div>
      <button @click="lab?.open(true)">jq Playground</button>
      <button @click="lab?.open()">環境與測資</button>
      <button class="primary" :disabled="blocked" @click="lab?.runSuite()">▶ Run TestSuite</button>
      <button :disabled="!host.writable" @click="save">儲存草稿</button>
      <button :disabled="!host.writable || source === initial" @click="cancel">取消變更</button>
    </nav>
    <div class="strip">
      <button @click="showPanel = !showPanel">{{ showPanel ? '收合詳情' : '節點詳情' }}</button>
      <code>{{ graph.method }} {{ graph.path }}</code>
      <button @click="commands">命令 ⌘K</button>
      <button :disabled="!history.length" @click="travel(true)">復原</button>
      <button :disabled="!future.length" @click="travel(false)">重做</button>
      <button :disabled="locked" @click="layout(false)">自動布局</button>
      <button :disabled="locked || !node" @click="duplicate">建立副本</button>
      <button v-if="marks.length" @click="copyNodes">複製 {{ marks.length }}</button>
      <button v-if="marks.length" @click="marks=[]">清除多選</button>
      <button v-if="clipboard.length" :disabled="locked" @click="pasteNodes">貼上 {{ clipboard.length }}</button>
      <button :disabled="locked || !node" @click="change(graph.clear(selected))">清除輸入對應</button>
      <span class="fill"></span>
      <button v-if="current.issue" class="bad" @click="locate()">⚠ 未同步 · {{ current.issue }}</button>
      <button v-else-if="blocked" class="bad" @click="focusNode(graph.problems[0].id);locate(graph.problems[0].field)">⚠ {{ graph.problems.length }} · {{ graph.problems[0].id }} {{ graph.problems[0].message }}</button>
      <span v-else class="good">✓ 對應完整</span>
      <button @click="showTrace = !showTrace">示範時間軸 {{ events.length }}</button>
    </div>
    <p v-if="note" class="bad" role="alert">{{ note }}</p>
    <div :key="fileVersion" class="workspace">
      <Flow v-show="view !== 'YAML'" ref="flow" :graph="graph" :marks="marks" @toggle="toggle" :locked="locked" :pinned="pinned"
        :model-value="selected" :status="status" @update:model-value="focusNode" @change="change" @error="note=$event" @commands="commands" />
      <section v-if="view !== 'Flow'" class="source">
        <div class="strip">
          <b class="filename" :title="filename">{{ filename }}</b>
          <button :disabled="locked" @click="change(source+'\nbroken: [')">插入錯誤</button>
          <button :disabled="!current.issue || !host.writable" @click="change(valid,undefined,true)">還原有效版</button>
        </div>
        <textarea ref="code" :value="source" @input="change(($event.target as HTMLTextAreaElement).value,undefined,true)" :readonly="!host.writable" aria-label="YAML 原始碼" spellcheck="false" />
      </section>
      <aside v-if="showPanel">
        <small>節點詳情　/　{{ graph.nodes.length }} 個節點</small>
        <select :value="selected" aria-label="選取節點" @change="focusNode(($event.target as HTMLSelectElement).value);flow?.reveal(selected)">
          <option v-for="n in graph.nodes" :key="n.id">{{ n.id }}</option>
        </select>
        <Inspector v-if="node" :key="node.id" :graph="graph" :node="node" :locked="locked"
          @change="change" @locate="locate()" @play="lab?.open(true,$event)" @error="note=$event"/>
        <details v-if="graph.problems.length"><summary>問題清單</summary>
          <button v-for="p in graph.problems" class="bad" @click="focusNode(p.id);locate(p.field)">{{ p.id }} · {{ p.message }}</button>
        </details>
        <details v-if="node">
          <summary>示範資料 · {{ node.id }}</summary>
          <pre>{{ JSON.stringify({node:node.id,inputs:node.inputs??{},mock:status[node.id]??'待執行'},null,2) }}</pre>
        </details>
        <h3>示範回放條件</h3>
        <label v-if="calls[0]"><input v-model="pinned" type="checkbox"> ⚑ Pin {{ calls[0].id }}</label>
        <label v-if="calls[1]"><input v-model="retry" type="checkbox"> {{ calls[1].id }} 503 後重試一次</label>
        <small>只影響示範時間軸。草稿不寫回原檔或線上實例。</small>
        <details v-if="node && !locked">
          <summary class="bad">移除節點</summary>
          <small>下游參照會保留，請重新對應。可復原。</small>
          <button class="bad" @click="change(graph.remove(node.id))">移除 {{ node.id }}</button>
        </details>
      </aside>
    </div>
    <section v-if="showTrace" class="trace">
      <div class="strip">
        <b>示範時間軸</b><small>合成事件 · 與 TestSuite 無關</small>
        <select v-model="breakpoint" aria-label="示範斷點">
          <option value="">無斷點</option>
          <option v-for="n in graph.nodes" :key="n.id" :value="n.id">斷點 · {{ n.id }}</option>
        </select>
        <button :disabled="blocked" @click="run(true)">單步</button>
        <button :disabled="blocked" @click="run(false)">播放／繼續</button>
        <strong v-if="stale" class="bad">結果過期，請重測</strong>
        <small v-else-if="!events.length">播放並觀察平行呼叫與重試</small>
        <span class="fill"></span>
        <code v-if="events[cursor]">{{ events[cursor]?.node }} · {{ events[cursor]?.label }} · +{{ events[cursor]?.start }} ms</code>
      </div>
      <button v-for="(row,i) in events" :key="i" :aria-pressed="cursor === i"
        class="event" @click="cursor = i; selected = row.node; flow?.reveal(row.node); showPanel = true">
        <b>{{ row.node }}</b><span :class="row.failed ? 'bad' : ''">{{ row.label }}</span>
        <span class="track"><i :class="{ failure: row.failed }" :style="{ left: row.start/scale+'%', width: row.duration/scale+'%' }"></i></span>
        <code>{{ row.duration }} ms</code>
      </button>
    </section>
  </div>
</template>
