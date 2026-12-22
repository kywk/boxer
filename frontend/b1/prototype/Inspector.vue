<script setup lang="ts">
import { computed, shallowRef, watch, useId } from 'vue'
import { parse, stringify } from 'yaml'
import { output, targets, type Graph, type Step } from './document'
import { t } from '../i18n'

const { graph, node, locked } = defineProps<{graph:Graph,node:Step,locked:boolean}>()
const emit = defineEmits<{change:[text:string,id?:string],play:[draft:string],locate:[],error:[message:string]}>()
const nextId=shallowRef('')
const key=shallowRef('')
const refText=shallowRef('')
const jq=shallowRef('')
const list=useId()
const caseName=shallowRef('')
const fieldName=shallowRef(Object.keys(node.inputs??{})[0]??'value')
const operator=shallowRef('==')
const literal=shallowRef('true')
const conditional=computed(()=>node.type==='branch'||node.type==='switch')
const ordered=computed(()=>node.type==='merge'&&node.mode!=='named')
function buildCondition(join=''){
  const path=fieldName.value
  if(!/^[A-Za-z_]\w*(\.[A-Za-z_]\w*)*$/.test(path) || !Object.hasOwn(node.inputs??{},path.split('.')[0])){
    emit('error',t('inspector.needField'))
    return
  }
  let expr='.'+path
  if(node.type==='branch'){
    let value:unknown=literal.value
    try{value=JSON.parse(literal.value)}catch{/* Treat plain text as a string. */}
    expr+=' '+operator.value+' '+JSON.stringify(value)
  }
  jq.value=join?'('+jq.value+') '+join+' ('+expr+')':expr
}
function setTarget(i:number,value:string){
  if(locked)return
  try{emit('change',graph.connectTarget(node.id,i,value.trim()))}
  catch(e){emit('error',String(e))}
}
function addCase(){
  const name=caseName.value
  if(!name || Object.hasOwn(node.cases??{},name)) return emit('error',t('inspector.needCase'))
  update('cases',{...node.cases,[name]:''})
  caseName.value=''
}
const full=shallowRef(false)
const advanced=['query','headers','body','auth','timeoutMs'] as const
const field=(k:string)=>(node as unknown as Record<string,unknown>)[k]
watch(()=>node.jq,v=>jq.value=v??'',{immediate:true})
const preview=computed(()=>{
  if (!nextId.value || nextId.value===node.id) return
  try { return graph.rename(node.id,nextId.value) }
  catch (e) { return String(e) }
})
function update(k:string,value:unknown) {
  if (!locked) emit('change',graph.set(node.id,k,value))
}
function configure(k:string,el:HTMLTextAreaElement) {
  try { update(k,parse(el.value)) }
  catch { emit('error',t('inspector.badFormat',{field:k})) }
}
function map(name:string,value:string|null) {
  if (locked) return
  try {
    emit('change',graph.map(node.id,name,value))
    key.value=refText.value=''
  } catch (e) { emit('error',String(e)) }
}
</script>

<template>
  <div class="inspector" :class="{expanded:full}" @keydown.esc="full=false">
    <div class="heading">
      <b>{{ node.type }}</b>
      <button @click="emit('locate')">{{ t('inspector.locate') }}</button>
      <button @click="full=!full">{{ full?t('inspector.collapse'):t('inspector.expand') }}</button>
    </div>
    <fieldset :disabled="locked">
      <details>
        <summary>{{ t('inspector.rename') }}</summary>
        <input v-model.trim="nextId" :aria-label="t('inspector.newId')" :placeholder="node.id">
        <small v-if="typeof preview==='string'" class="bad">{{ preview }}</small>
        <template v-else-if="preview">
          <p>{{ t('inspector.renameScope',{from:node.id,to:nextId}) }}</p>
          <small v-for="line in preview.changes">{{ line }}</small>
          <small class="bad" v-for="line in preview.warnings">{{ line }}</small>
          <button @click="emit('change',preview.text,nextId)">{{ t('inspector.applyRename') }}</button>
        </template>
      </details>
      <template v-if="node.type==='call'">
        <h3>HTTP Call</h3>
        <label>{{ t('inspector.service') }}<input :value="node.service" :list="list+'-services'" placeholder="service-api" @change="update('service',($event.target as HTMLInputElement).value)"></label>
        <datalist :id="list+'-services'"><option v-for="s in new Set(graph.nodes.map(n=>n.service).filter(Boolean))" :value="s"/></datalist>
        <label>{{ t('inspector.method') }}<select :value="node.method" @change="update('method',($event.target as HTMLSelectElement).value)">
          <option v-for="m in ['GET','POST','PUT','PATCH','DELETE','HEAD','OPTIONS']">{{ m }}</option>
        </select></label>
        <label>{{ t('inspector.path') }}<input :value="node.path" @change="update('path',($event.target as HTMLInputElement).value)"></label>
        <details>
          <summary>{{ t('inspector.advanced') }}</summary>
          <small>{{ t('inspector.advancedHint') }}</small>
          <label v-for="k in advanced" :key="k">{{ k }}
            <textarea rows="2" :value="field(k)==null?'':stringify(field(k))" @change="configure(k,$event.target as HTMLTextAreaElement)"/>
          </label>
        </details>
      </template>
      <template v-if="node.type==='merge'">
        <label>{{ t('inspector.mergeMode') }}<select :value="node.mode" @change="emit('change',graph.mergeMode(node,($event.target as HTMLSelectElement).value))">
          <option v-for="m in (['named','object','array','byKey'] as const)" :key="m" :value="m">{{ t(`inspector.mode.${m}`) }}</option>
        </select></label>
        <label v-if="node.mode==='byKey'">{{ t('inspector.mergeKey') }}<input :value="node.key" placeholder="id" @change="update('key',($event.target as HTMLInputElement).value)"></label>
        <small>{{ t('inspector.mergeHint') }}</small>
      </template>
      <h3>{{ ordered?t('inspector.mergeSources'):t('inspector.mapping') }}</h3>
      <datalist :id="list"><option v-for="n in graph.nodes.filter(n=>n!==node)" :value="output(n)"/></datalist>
      <template v-if="!ordered">
      <label v-for="(value,k) in node.inputs" :key="k">{{ k }}
        <input :value="value" :list="list" :placeholder="t('inspector.dropSource')" @dragover.prevent
          @drop.prevent="map(String(k),$event.dataTransfer!.getData('text/plain'))"
          @change="map(String(k),($event.target as HTMLInputElement).value.trim()||null)">
      </label>
      <form @submit.prevent="map(key,refText)">
        <input required v-model.trim="key" :placeholder="t('inspector.inputName')" :aria-label="t('inspector.inputName')">
        <input required v-model.trim="refText" :list="list" :placeholder="t('inspector.sourceField')" :aria-label="t('inspector.sourceField')">
        <button>{{ t('inspector.map') }}</button>
      </form>
      </template>
      <details v-if="conditional" open>
        <summary>{{ node.type==='branch'?t('inspector.buildIf'):t('inspector.pickSwitch') }}</summary>
        <input v-model.trim="fieldName" placeholder="customer.type" :aria-label="t('inspector.conditionField')">
        <template v-if="node.type==='branch'">
          <select v-model="operator" :aria-label="t('inspector.operator')"><option v-for="op in ['==','!=','>','>=','<','<=']">{{ op }}</option></select>
          <input v-model="literal" :aria-label="t('inspector.value')" :placeholder="t('inspector.valuePlaceholder')">
        </template>
        <small>{{ t('inspector.conditionHint') }}</small>
        <button @click="buildCondition()">{{ t('inspector.generateJq') }}</button>
        <template v-if="node.type==='branch' && jq.trim()">
          <button @click="buildCondition('and')">＋ AND</button>
          <button @click="buildCondition('or')">＋ OR</button>
        </template>
      </details>
      <template v-if="node.type==='jq'||conditional">
        <h3>{{ t('inspector.jqLength',{count:jq.length}) }}</h3>
        <textarea aria-label="jq" v-model="jq" :rows="conditional?3:8" spellcheck="false"/>
        <button class="primary" :disabled="!jq.trim()||jq===node.jq" @click="update('jq',jq)">{{ t('inspector.applyJq') }}</button>
        <button @click="jq=node.jq??''">{{ t('inspector.revert') }}</button>
        <button @click="emit('play',jq)">jq Playground</button>
        <small>{{ t('inspector.jqHint') }}</small>
      </template>
      <template v-if="conditional || ordered">
        <h3 v-if="conditional">{{ t('inspector.matchedOnly') }}</h3>
        <div v-for="(target,i) in targets(node)" :key="target.label" class="choice-row">
          <label>{{ target.label }}
            <input :value="target.ref" :list="list" :placeholder="t('inspector.pickSource')" @dragover.prevent
              @drop.prevent="setTarget(i,$event.dataTransfer!.getData('text/plain'))"
              @change="setTarget(i,($event.target as HTMLInputElement).value)">
          </label>
          <button v-if="ordered" @click="update('branches',node.branches!.filter((_,j)=>i!==j))">{{ t('common.remove') }}</button>
          <button v-if="target.path[0]==='cases'" @click="update('cases',Object.fromEntries(Object.entries(node.cases!).filter(([k])=>k!==target.path[1])))">{{ t('common.remove') }}</button>
        </div>
        <button v-if="ordered" @click="update('branches',[...(node.branches??[]),''])">{{ t('inspector.addMergeSource') }}</button>
        <form v-if="node.type==='switch'" @submit.prevent="addCase">
          <input required v-model.trim="caseName" :aria-label="t('inspector.caseValue')" placeholder="VIP">
          <button>＋ Case</button>
        </form>
      </template>
    </fieldset>
  </div>
</template>
