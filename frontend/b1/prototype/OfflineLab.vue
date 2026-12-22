<script setup lang="ts">
import { computed, shallowRef, useTemplateRef, watch } from 'vue'
import { downloadYaml, readLabFile } from './localFile'
import { simulate, runJQ } from '../engine'
import environment from './environment.yaml?raw'
import tests from './tests.yaml?raw'
import offers from './offers.yaml?raw'
import offerEnvironment from './offer-environment.yaml?raw'
import { fixtures, sampleInputs, type Pin } from './offline'
import type { Step } from './document'
import { t } from '../i18n'

const props = defineProps<{fileAccess?:boolean, source:string, composition:string, endpoint?:string, node?:Step, calls:Step[], locked:boolean, blocked:boolean}>()
const emit = defineEmits<{apply:[filter:string]}>()
const dialog = useTemplateRef('dialog')
const envPicker = useTemplateRef<HTMLInputElement>('envPicker')
const suitePicker = useTemplateRef<HTMLInputElement>('suitePicker')
const playground = shallowRef(false)
const hasFilter = computed(()=>['jq','branch','switch'].includes(props.node?.type??''))
const offerDemo = props.composition === 'offer-selection'
const env = shallowRef(offerDemo ? offerEnvironment : environment)
const suite = shallowRef(offerDemo ? offers : tests.replace('composition: customer-overview','composition: '+props.composition))
const name = shallowRef(offerDemo ? 'vip' : 'active-only')
const target = shallowRef(props.calls[0]?.id ?? '')
const pin = shallowRef<Pin>()
const context = computed(()=>JSON.stringify([props.source,env.value,suite.value,name.value]))
const stale = computed(()=>pin.value && pin.value.context!==context.value)
const filter = shallowRef('.')
const mode = shallowRef('single')
const input = shallowRef('{}')
const busy = shallowRef(false)
const error = shallowRef('')
const output = shallowRef('')
const verification = shallowRef('')
const metrics = shallowRef('')
const pretty = (data:unknown)=>JSON.stringify(data,null,2)
function clear() {
  error.value=output.value=verification.value=metrics.value=''
}
watch([context,pin,filter,mode,input,playground],clear,{flush:'sync'})
async function importLab(event: Event, kind: 'Environment' | 'TestSuite') {
  const picker = event.target as HTMLInputElement
  const file = picker.files?.[0]
  picker.value = ''
  if (!file || busy.value) return
  busy.value = true
  clear()
  try {
    const { text, firstCase } = await readLabFile(file, kind)
    pin.value = undefined
    if (kind === 'Environment') env.value = text
    else {
      suite.value = text
      name.value = firstCase
    }
  } catch (e) { error.value = String(e) }
  finally { busy.value = false }
}
function togglePin() {
  clear()
  if (pin.value) { pin.value=undefined; return }
  try {
    const samples = fixtures(suite.value,name.value).mocks?.[target.value]
    if (!Array.isArray(samples) || !samples.length) throw Error(t('lab.missingSamples'))
    pin.value={name:name.value,id:target.value,samples,context:context.value}
  } catch (e) { error.value=String(e) }
}
function loadInput() {
  clear()
  try {
    const {mocks,request}=fixtures(suite.value,name.value,pin.value)
    input.value=pretty(sampleInputs(props.node?.inputs??{},mocks,props.endpoint,request?.path))
  } catch (e) { input.value='{}'; error.value=String(e) }
}
function open(jq=false,draft?:string) {
  playground.value=jq
  if (jq && hasFilter.value && props.node) {
    filter.value=draft??props.node.jq??'.'
    mode.value=props.node.outputMode??'single'
    loadInput()
  }
  dialog.value?.showModal()
}
async function run() {
  if ((!playground.value && props.blocked) || busy.value) return
  clear()
  busy.value=true
  const start=performance.now()
  try {
    if (playground.value) {
      const data=JSON.parse(input.value)
      if (!data || typeof data!=='object' || Array.isArray(data)) throw Error(t('lab.inputObject'))
      output.value=pretty(await runJQ(filter.value,data,mode.value))
    } else {
      const text=pin.value ? fixtures(suite.value,name.value,pin.value).text : suite.value
      const args=[props.source,env.value,text] as const
      if (name.value) output.value=pretty(await simulate(...args,name.value))
      verification.value=pretty(await simulate(...args,''))
    }
  } catch (e) { error.value=output.value?t('lab.suiteFailed',{error:String(e)}):String(e) }
  finally {
    metrics.value=t('lab.metrics',{ms:Math.round(performance.now()-start),bytes:new Blob([output.value,verification.value]).size})
    busy.value=false
  }
}
function runSuite() {
  if (props.blocked || busy.value) return
  open()
  run()
}
defineExpose({open,runSuite})
</script>

<template>
  <dialog ref="dialog" class="lab" @cancel="busy && $event.preventDefault()" @keydown.stop>
    <div class="heading">
      <b>{{ playground?'jq Playground':'TestSuite' }} · {{ composition }}</b>
      <button :disabled="busy" @click="dialog?.close()">{{ t('common.close') }}</button>
    </div>
    <p>{{ t('lab.notice') }}</p>
    <p v-if="blocked" class="bad" role="alert">{{ t('lab.blocked') }}</p>
    <fieldset :disabled="busy">
      <div class="strip">
        <template v-if="playground">
          <label>{{ t('lab.outputMode') }} <select v-model="mode"><option>single</option><option>first</option><option>array</option></select></label>
          <button v-if="hasFilter" @click="loadInput">{{ t('lab.loadMock',{name}) }}</button>
          <button v-if="hasFilter && node" :disabled="locked || !filter.trim()" @click="emit('apply',filter); dialog?.close()">{{ t('lab.applyJq',{id:node.id}) }}</button>
        </template>
        <template v-else>
          <label>{{ t('lab.case') }} <input v-model.trim="name" size="14" :placeholder="t('lab.casePlaceholder')"></label>
          <select v-model="target" :aria-label="t('lab.pinTarget')" :disabled="!!pin"><option v-for="call in calls" :key="call.id">{{ call.id }}</option></select>
          <button :aria-pressed="!!pin" @click="togglePin">{{ pin?t('lab.unpin',{id:pin.id}):'Pin Mock' }}</button>
        </template>
        <span class="fill"></span>
        <button class="primary" :disabled="blocked && !playground" @click="run">{{ busy?t('lab.running'):playground?t('lab.runJq'):'Run TestSuite' }}</button>
      </div>
      <details v-if="pin">
        <summary :class="{bad:stale}">{{ stale?t('lab.pinStale'):t('lab.pinSnapshot') }} · {{ pin.name }} / {{ pin.id }}</summary>
        <pre>{{ pretty(pin.samples) }}</pre>
      </details>
      <div class="lab-columns">
        <template v-if="playground">
          <label>{{ t('lab.inputLabel') }}<textarea v-model="input" spellcheck="false"/></label>
          <label>{{ t('lab.filterLabel') }}<textarea v-model="filter" spellcheck="false"/></label>
        </template>
        <template v-else>
          <div>
            <input ref="envPicker" type="file" hidden accept=".yaml,.yml" @change="importLab($event,'Environment')">
            <button v-if="fileAccess" @click="envPicker?.click()">{{ t('lab.import',{kind:'Environment'}) }}</button>
            <button v-if="fileAccess" @click="downloadYaml('environment.yaml',env)">{{ t('lab.export',{kind:'Environment'}) }}</button>
            <label>environment.yaml<textarea v-model="env" spellcheck="false"/></label>
          </div>
          <div>
            <input ref="suitePicker" type="file" hidden accept=".yaml,.yml" @change="importLab($event,'TestSuite')">
            <button v-if="fileAccess" @click="suitePicker?.click()">{{ t('lab.import',{kind:'TestSuite'}) }}</button>
            <button v-if="fileAccess" @click="downloadYaml('tests.yaml',suite)">{{ t('lab.export',{kind:'TestSuite'}) }}</button>
            <label>tests.yaml<textarea v-model="suite" spellcheck="false"/></label>
          </div>
        </template>
        <section aria-live="polite">
          <b>{{ playground?t('lab.jqOutput'):name ? t('lab.caseResponse',{name}):t('lab.suiteResult') }}</b>
          <pre v-if="output">{{ output }}</pre>
          <p v-if="verification" class="good">{{ t('lab.suitePassed',{result:verification}) }}</p>
          <pre v-if="error" class="bad" role="alert">{{ error }}</pre>
          <small>{{ busy?t('lab.running'):metrics || t('lab.notRun') }}</small>
        </section>
      </div>
    </fieldset>
  </dialog>
</template>
