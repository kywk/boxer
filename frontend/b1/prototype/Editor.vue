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
import { t } from '../i18n'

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
  ...Object.keys(library).map(k=>({label:t('editor.add',{kind:k==='call'?'HTTP Call':k}),disabled:locked.value,run:()=>{
    view.value='Flow'
    flow.value?.add(k as Kind)
  }})),
  ...graph.value.nodes.map(n=>({label:t('editor.select',{id:n.id}),disabled:false,run:()=>{focusNode(n.id);flow.value?.reveal(n.id)}})),
  {label:t('editor.layoutHorizontal'),disabled:locked.value,run:()=>layout(false)},
  {label:t('editor.layoutVertical'),disabled:locked.value,run:()=>layout(true)},
  {label:t('editor.validate'),disabled:false,run:()=>{if(blocked.value) locate();else note.value=t('editor.validated')}},
  {label:'Run TestSuite',disabled:blocked.value,run:()=>lab.value?.runSuite()},
  ...(local ? [{label:t('common.importYaml'),disabled:!host.writable,run:()=>picker.value?.click()}] : []),
  {label:t('common.exportYaml'),disabled:!local && blocked.value,run:download},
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
      <div class="heading"><b>{{ t('editor.commandPalette') }}</b><button @click="panel?.close()">{{ t('common.close') }}</button></div>
      <input autofocus v-model="query" :placeholder="t('editor.searchCommands')" :aria-label="t('editor.searchCommands')">
      <button v-for="a in actions" :disabled="a.disabled" :key="a.label" @click="panel?.close();a.run()">{{ a.label }}</button>
    </dialog>
    <nav :aria-label="t('editor.toolbar')">
      <slot name="identity" :changed="source !== host.source" :failed="saveFailed">
        <div class="identity">
          <b :title="graph.name">{{ graph.name }}</b>
          <small :class="{ bad: saveFailed }">Sandbox · {{ host.writable ? t(saved) : t('editor.readOnlyNoAccess') }}</small>
        </div>
      </slot>
      <div v-if="local" class="file-actions" role="group" :aria-label="t('editor.localFile')">
        <input ref="picker" hidden type="file" accept=".yaml,.yml" :aria-label="t('editor.chooseYaml')" @change="pickFile">
        <button @click="picker?.click()">{{ t('common.importYaml') }}</button>
        <button :title="t('editor.exportHint')" @click="download">{{ t('common.exportYaml') }}</button>
        <div class="identity" role="status">
          <b :title="filename">{{ filename }}</b>
          <small :class="{ bad: dirty }">{{ dirty ? t('editor.notExported') : t('editor.noWriteBack') }}</small>
        </div>
      </div>
      <span class="fill"></span>
      <div class="tabs" role="group" :aria-label="t('editor.views')">
        <button v-for="tab in ['Flow','Split','YAML']" :key="tab" :aria-pressed="view === tab" @click="view = tab">{{ tab }}</button>
      </div>
      <button @click="lab?.open(true)">jq Playground</button>
      <button @click="lab?.open()">{{ t('editor.envAndTests') }}</button>
      <button :class="{ primary: !host.session }" :disabled="blocked" @click="lab?.runSuite()">{{ host.session ? t('editor.runTests') : '▶ Run TestSuite' }}</button>
      <button v-if="!host.session" :disabled="!host.writable" @click="save">{{ t('editor.saveDraft') }}</button>
      <button :disabled="!host.writable || source === initial" @click="cancel">{{ t('editor.cancelChanges') }}</button>
      <slot name="actions" />
    </nav>
    <div class="strip">
      <button @click="showPanel = !showPanel">{{ showPanel ? t('editor.hideDetails') : t('editor.nodeDetails') }}</button>
      <code>{{ graph.method }} {{ graph.path }}</code>
      <button @click="commands">{{ t('editor.commands') }}</button>
      <button :disabled="!history.length" @click="travel(true)">{{ t('editor.undo') }}</button>
      <button :disabled="!future.length" @click="travel(false)">{{ t('editor.redo') }}</button>
      <button :disabled="locked" @click="layout(false)">{{ t('editor.autoLayout') }}</button>
      <button :disabled="locked || !node" @click="revealCopy(duplicate())">{{ t('editor.duplicate') }}</button>
      <button v-if="marks.length" @click="copyNodes">{{ t('editor.copyCount',{count:marks.length}) }}</button>
      <button v-if="marks.length" @click="marks=[]">{{ t('editor.clearMarks') }}</button>
      <button v-if="clipboard.length" :disabled="locked" @click="revealCopy(pasteNodes())">{{ t('editor.pasteCount',{count:clipboard.length}) }}</button>
      <button :disabled="locked || !node" @click="change(graph.clear(selected))">{{ t('editor.clearInputs') }}</button>
      <span class="fill"></span>
      <button v-if="current.issue" class="bad" @click="locate()">{{ t('editor.outOfSync',{issue:current.issue}) }}</button>
      <button v-else-if="blocked" class="bad" @click="focusNode(graph.problems[0].id);locate(graph.problems[0].field)">⚠ {{ graph.problems.length }} · {{ graph.problems[0].id }} {{ graph.problems[0].message }}</button>
      <span v-else class="good">{{ t('editor.mappingComplete') }}</span>
      <button @click="showTrace = !showTrace">{{ t('editor.demoTimeline') }} {{ events.length }}</button>
    </div>
    <p v-if="note" class="bad" role="alert">{{ note }}</p>
    <div :key="fileVersion" class="workspace">
      <Flow v-show="view !== 'YAML'" ref="flow" :graph="graph" :marks="marks" @toggle="toggle" :locked="locked" :pinned="pinned"
        :model-value="selected" :status="status" @update:model-value="focusNode" @change="change" @error="note=$event" @commands="commands" />
      <section v-if="view !== 'Flow'" class="source">
        <div class="strip">
          <b class="filename" :title="filename">{{ filename }}</b>
          <button :disabled="locked" @click="change(source+'\nbroken: [')">{{ t('editor.insertError') }}</button>
          <button :disabled="!current.issue || !host.writable" @click="change(valid,undefined,true)">{{ t('editor.restoreValid') }}</button>
        </div>
        <textarea ref="code" :value="source" @input="change(($event.target as HTMLTextAreaElement).value,undefined,true)" :readonly="!host.writable" :aria-label="t('editor.yamlSource')" spellcheck="false" />
      </section>
      <aside v-if="showPanel">
        <small>{{ t('editor.detailsHeader',{count:graph.nodes.length}) }}</small>
        <select :value="selected" :aria-label="t('editor.selectNode')" @change="focusNode(($event.target as HTMLSelectElement).value);flow?.reveal(selected)">
          <option v-for="n in graph.nodes" :key="n.id">{{ n.id }}</option>
        </select>
        <Inspector v-if="node" :key="node.id" :graph="graph" :node="node" :locked="locked"
          @change="change" @locate="locate()" @play="lab?.open(true,$event)" @error="note=$event"/>
        <details v-if="graph.problems.length"><summary>{{ t('editor.problems') }}</summary>
          <button v-for="p in graph.problems" class="bad" @click="focusNode(p.id);locate(p.field)">{{ p.id }} · {{ p.message }}</button>
        </details>
        <details v-if="node">
          <summary>{{ t('editor.demoData',{id:node.id}) }}</summary>
          <pre>{{ JSON.stringify({node:node.id,inputs:node.inputs??{},mock:status[node.id]??t('editor.pending')},null,2) }}</pre>
        </details>
        <h3>{{ t('editor.replayConditions') }}</h3>
        <label v-if="calls[0]"><input v-model="pinned" type="checkbox"> ⚑ Pin {{ calls[0].id }}</label>
        <label v-if="calls[1]"><input v-model="retry" type="checkbox"> {{ t('editor.retryAfter503',{id:calls[1].id}) }}</label>
        <small>{{ t('editor.replayNote') }}</small>
        <details v-if="node && !locked">
          <summary class="bad">{{ t('editor.removeNode') }}</summary>
          <small>{{ t('editor.removeHint') }}</small>
          <button class="bad" @click="change(graph.remove(node.id))">{{ t('editor.removeId',{id:node.id}) }}</button>
        </details>
      </aside>
    </div>
    <section v-if="showTrace" class="trace">
      <div class="strip">
        <b>{{ t('editor.demoTimeline') }}</b><small>{{ t('editor.syntheticEvents') }}</small>
        <select v-model="breakpoint" :aria-label="t('editor.breakpoint')">
          <option value="">{{ t('editor.noBreakpoint') }}</option>
          <option v-for="n in graph.nodes" :key="n.id" :value="n.id">{{ t('editor.breakpointAt',{id:n.id}) }}</option>
        </select>
        <button :disabled="blocked" @click="play(true)">{{ t('editor.step') }}</button>
        <button :disabled="blocked" @click="play(false)">{{ t('editor.play') }}</button>
        <strong v-if="stale" class="bad">{{ t('editor.staleTrace') }}</strong>
        <small v-else-if="!events.length">{{ t('editor.traceHint') }}</small>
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
