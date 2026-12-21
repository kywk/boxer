<script setup lang="ts">
import { computed, nextTick, shallowRef, useTemplateRef, watch } from 'vue'
import type { Host } from '../manager/hosts'
import Inspector from './Inspector.vue'
import { library, type Kind } from './document'
import { useFileDraft } from './useFileDraft'
import { useSelection } from './useSelection'
import { useSimulationTrace } from './useSimulationTrace'
import OfflineLab from './OfflineLab.vue'
import Flow from './Flow.vue'

const { host } = defineProps<{ host: Host }>()
const {
  local, filename, fileVersion, initial, dirty, saved, saveFailed, note,
  source, selected, history, future, travel, current, graph, valid, locked, blocked,
  change, cancel, save, canLeave, importFile, download,
} = useFileDraft(host)
defineExpose({ canLeave })
const {
  node, marks, clipboard, toggle, copyNodes, pasteNodes, duplicate, resetSelection,
} = useSelection(graph, selected, locked, change)
const {
  breakpoint, pinned, retry, showTrace, events, scale, cursor, stale, status, run, resetTrace,
} = useSimulationTrace(graph, blocked, () => current.value.issue)
if (host.session) showTrace.value = false
watch(fileVersion, () => {
  resetSelection()
  resetTrace()
}, { flush: 'sync' })

const picker = useTemplateRef<HTMLInputElement>('picker')
function pickFile() {
  const input = picker.value
  const file = input?.files?.[0]
  if (!input || !file) return
  input.value = ''
  return importFile(file)
}

const view = shallowRef(current.value.issue ? 'Split' : 'Flow')
watch(source, () => {
  if (current.value.issue && view.value === 'Flow') view.value = 'Split'
})
const calls = computed(()=>graph.value.nodes.filter(n=>n.type==='call'))
const lab = useTemplateRef('lab')
const flow = useTemplateRef('flow')
const panel = useTemplateRef('panel')
const query = shallowRef('')
function commands() {
  query.value=''
  panel.value?.showModal()
}
function shortcut(e:KeyboardEvent) {
  if (!(e.ctrlKey||e.metaKey) || (e.target as HTMLElement).matches('input,textarea,select')) return
  const k=e.key.toLowerCase()
  if (k==='k') commands()
  else if (k==='z') travel(!e.shiftKey)
  else if (k==='d') revealCopy(duplicate())
  else if (k==='c' && !window.getSelection()?.toString()) copyNodes()
  else if (k==='v' && clipboard.value.length) revealCopy(pasteNodes())
  else return
  e.preventDefault()
}
function revealCopy(id?: string) {
  if (id) nextTick(() => flow.value?.reveal(id))
}
function layout(vertical:boolean) {
  change(graph.value.layout(vertical))
  nextTick(()=>flow.value?.fit())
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
const showPanel = shallowRef(true)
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
function play(step: boolean) {
  const id = run(step)
  if (!id) return
  selected.value = id
  flow.value?.reveal(id)
}
</script>

<template>
  <div class="editor" tabindex="0" @keydown="shortcut">
    <OfflineLab :file-access="local" :key="fileVersion" ref="lab" :source="source" :composition="graph.name" :endpoint="graph.path" :node="node" :calls="calls" :locked="locked" :blocked="blocked"
      @apply="change(graph.set(selected,'jq',$event))"/>
    <dialog ref="panel" @click.self="panel?.close()">
      <div class="heading"><b>命令面板</b><button @click="panel?.close()">關閉</button></div>
      <input autofocus v-model="query" placeholder="搜尋節點或命令" aria-label="搜尋節點或命令">
      <button v-for="a in actions" :disabled="a.disabled" :key="a.label" @click="panel?.close();a.run()">{{ a.label }}</button>
    </dialog>
    <nav aria-label="編輯器工具列">
      <slot name="identity" :changed="source !== host.source" :failed="saveFailed">
        <div class="identity">
          <b :title="graph.name">{{ graph.name }}</b>
          <small :class="{ bad: saveFailed }">Sandbox · {{ host.writable ? saved : '唯讀 · 無修改權限' }}</small>
        </div>
      </slot>
      <div v-if="local" class="file-actions" role="group" aria-label="本機檔案">
        <input ref="picker" hidden type="file" accept=".yaml,.yml" aria-label="選擇 YAML 檔案" @change="pickFile">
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
      <button :class="{ primary: !host.session }" :disabled="blocked" @click="lab?.runSuite()">{{ host.session ? '執行測試' : '▶ Run TestSuite' }}</button>
      <button v-if="!host.session" :disabled="!host.writable" @click="save">儲存草稿</button>
      <button :disabled="!host.writable || source === initial" @click="cancel">取消變更</button>
      <slot name="actions" />
    </nav>
    <div class="strip">
      <button @click="showPanel = !showPanel">{{ showPanel ? '收合詳情' : '節點詳情' }}</button>
      <code>{{ graph.method }} {{ graph.path }}</code>
      <button @click="commands">命令 ⌘K</button>
      <button :disabled="!history.length" @click="travel(true)">復原</button>
      <button :disabled="!future.length" @click="travel(false)">重做</button>
      <button :disabled="locked" @click="layout(false)">自動布局</button>
      <button :disabled="locked || !node" @click="revealCopy(duplicate())">建立副本</button>
      <button v-if="marks.length" @click="copyNodes">複製 {{ marks.length }}</button>
      <button v-if="marks.length" @click="marks=[]">清除多選</button>
      <button v-if="clipboard.length" :disabled="locked" @click="revealCopy(pasteNodes())">貼上 {{ clipboard.length }}</button>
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
        <button :disabled="blocked" @click="play(true)">單步</button>
        <button :disabled="blocked" @click="play(false)">播放／繼續</button>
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
