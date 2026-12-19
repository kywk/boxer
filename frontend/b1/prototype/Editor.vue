<script setup lang="ts">
import { computed, nextTick, shallowRef, useTemplateRef, watch } from 'vue'
import { drafts } from '../manager/drafts'
import type { Host } from '../manager/hosts'
import { inspect, nodes, type Field, type NodeId } from './document'
import { simulate } from './trace'
import Flow from './Flow.vue'

const { host } = defineProps<{ host: Host }>()
const storage = drafts(host)
const saved = shallowRef('本機草稿')
let initial = host.source!
try { initial = storage.read() ?? initial }
catch { saved.value = '讀取失敗' }
const source = shallowRef(initial)
const valid = shallowRef(host.source!)
const current = computed(() => inspect(source.value))
const graph = computed(() => inspect(valid.value).graph!)
const locked = computed(() => !host.writable || !!current.value.issue)
const blocked = computed(() => !!current.value.issue || graph.value.links.length !== 2)
const view = shallowRef(current.value.issue ? 'Split' : 'Flow')
const selected = shallowRef<NodeId>('compose')
const code = useTemplateRef<HTMLTextAreaElement>('code')
const pinned = shallowRef(false)
const retry = shallowRef(true)
const showPanel = shallowRef(true)
const showTrace = shallowRef(true)
const note = shallowRef('')
const events = shallowRef<ReturnType<typeof simulate>>([])
const cursor = shallowRef(-1)
const signature = computed(() => JSON.stringify([source.value, pinned.value, retry.value]))
const lastRun = shallowRef('')
const stale = computed(() => !!events.value.length && signature.value !== lastRun.value)
const status = computed(() => {
  const result: Partial<Record<NodeId,string>> = {}
  for (const row of events.value) result[row.node] = row.label + ' · ' + row.duration + ' ms'
  return stale.value ? {} : result
})
function save() {
  try { storage.save(source.value); saved.value = '已存本機' }
  catch { saved.value = '儲存失敗，請重試' }
}
watch(source, () => {
  if (current.value.graph) valid.value = source.value
  note.value = ''
  save()
}, { immediate: false })
if (current.value.graph) valid.value = initial
function resetLinks() {
  const first = graph.value.map('customer', false)
  const next = first && inspect(first).graph?.map('policies', false)
  if (next) source.value = next
  else note.value = '請在 YAML 補回 compose.inputs 的兩個純量欄位'
}
function map(field: Field, connected: boolean) {
  if (locked.value) return
  const next = graph.value.map(field, connected)
  if (next === undefined) note.value = '請在 YAML 補回 compose.inputs.' + field + ' 純量欄位'
  else source.value = next
  selected.value = 'compose'
}
async function locate() {
  if (view.value === 'Flow') view.value = 'Split'
  await nextTick()
  const pos = current.value.issue ? current.value.offset : source.value.indexOf('id: ' + selected.value)
  code.value?.focus()
  code.value?.setSelectionRange(pos, pos + 1)
}
function focusNode(id: NodeId) {
  selected.value = id
  cursor.value = events.value.findIndex(e => e.node === id)
  showPanel.value = true
}
function run(step: boolean) {
  if (blocked.value) return
  const all = simulate(pinned.value, retry.value)
  const count = step && !stale.value && events.value.length < all.length ? events.value.length + 1 : 1
  events.value = step ? all.slice(0, count) : all
  lastRun.value = signature.value
  showTrace.value = true
  cursor.value = events.value.length - 1
  selected.value = events.value[cursor.value]!.node
}
function cancel() {
  source.value = initial
  save()
}
</script>

<template>
  <div class="editor">
    <nav>
      <b>{{ graph.name }}</b><small>Sandbox · {{ host.writable ? saved : '唯讀 · 無修改權限' }}</small>
      <span class="fill"></span>
      <div class="tabs">
        <button v-for="tab in ['Flow','Split','YAML']" :key="tab" :aria-pressed="view === tab" @click="view = tab">{{ tab }}</button>
      </div>
      <button :disabled="blocked" @click="run(true)">單步</button>
      <button class="primary" :disabled="blocked" @click="run(false)">▶ 測試 Mock</button>
      <button :disabled="!host.writable" @click="save">儲存草稿</button>
      <button :disabled="!host.writable || source === initial" @click="cancel">取消變更</button>
    </nav>
    <div class="strip">
      <button @click="showPanel = !showPanel">{{ showPanel ? '收合詳情' : '節點詳情' }}</button>
      <code>GET {{ graph.path }}</code>
      <button :disabled="locked" @click="resetLinks">清除兩組對應</button>
      <span class="fill"></span>
      <button v-if="current.issue" class="bad" @click="locate">⚠ 未同步 · {{ current.issue }}</button>
      <span v-else-if="blocked" class="bad">⚠ 請完成兩個輸入對應</span>
      <span v-else class="good">✓ 對應完整</span>
      <button @click="showTrace = !showTrace">時間軸 {{ events.length }}</button>
    </div>
    <p v-if="note" class="bad" role="alert">{{ note }}</p>
    <div class="workspace">
      <Flow v-show="view !== 'YAML'" :links="graph.links" :locked="locked" :pinned="pinned"
        :model-value="selected" :status="status" @update:model-value="focusNode" @map="map" />
      <section v-if="view !== 'Flow'" class="source">
        <div class="strip">
          <b>composition.yaml</b>
          <button :disabled="locked" @click="source += '\nbroken: ['">插入錯誤</button>
          <button :disabled="!current.issue || !host.writable" @click="source = valid">還原有效版</button>
        </div>
        <textarea ref="code" v-model="source" :readonly="!host.writable" aria-label="YAML 原始碼" spellcheck="false" />
      </section>
      <aside v-if="showPanel">
        <small>節點詳情　/　{{ nodes.indexOf(selected) + 1 }} OF 4</small>
        <h2>{{ selected }}</h2>
        <select :value="selected" aria-label="選取節點" @change="focusNode(($event.target as HTMLSelectElement).value as NodeId)">
          <option v-for="node in nodes" :key="node">{{ node }}</option>
        </select>
        <button @click="locate">定位 YAML</button>
        <h3>合成資料 · {{ selected }}</h3>
        <pre>{{ JSON.stringify(selected === 'customer' ? {id:'C-104',name:'陳○安'} :
          selected === 'policies' ? {items:[{id:'P-72',active:true}]} :
          {id:'C-104',name:'陳○安',activePolicies:['P-72']}, null, 2) }}</pre>
        <h3>測試條件</h3>
        <label><input v-model="pinned" type="checkbox"> ⚑ Pin 客戶資料</label>
        <label><input v-model="retry" type="checkbox"> 保單 503 後重試一次</label>
        <small>僅模擬，無 Live 授權。草稿不寫回原檔或線上實例。</small>
      </aside>
    </div>
    <section v-if="showTrace" class="trace">
      <div class="strip">
        <b>執行時間軸</b><small>Mock · 外部請求 0</small>
        <strong v-if="stale" class="bad">結果過期，請重測</strong>
        <small v-else-if="!events.length">按「測試 Mock」觀察平行呼叫與重試</small>
        <span class="fill"></span>
        <code v-if="events[cursor]">{{ events[cursor]?.node }} · {{ events[cursor]?.label }} · +{{ events[cursor]?.start }} ms</code>
      </div>
      <button v-for="(row,i) in events" :key="i" :aria-pressed="cursor === i"
        class="event" @click="cursor = i; selected = row.node; showPanel = true">
        <b>{{ row.node }}</b><span :class="row.failed ? 'bad' : ''">{{ row.label }}</span>
        <span class="track"><i :class="{ failure: row.failed }" :style="{ left: row.start/2.52+'%', width: row.duration/2.52+'%' }"></i></span>
        <code>{{ row.duration }} ms</code>
      </button>
    </section>
  </div>
</template>
