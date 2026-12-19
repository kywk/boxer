<script setup lang="ts">
import { computed, shallowRef, watch, useId } from 'vue'
import { parse, stringify } from 'yaml'
import { output, type Graph, type Step } from './document'

const { graph, node, locked } = defineProps<{graph:Graph,node:Step,locked:boolean}>()
const emit = defineEmits<{change:[text:string,id?:string],play:[draft:string],locate:[],error:[message:string]}>()
const nextId=shallowRef('')
const key=shallowRef('')
const refText=shallowRef('')
const jq=shallowRef('')
const list=useId()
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
  catch { emit('error',k+' 格式錯誤，請使用 YAML 或 JSON') }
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
      <button @click="emit('locate')">定位 YAML</button>
      <button @click="full=!full">{{ full?'收回':'展開' }}</button>
    </div>
    <fieldset :disabled="locked">
      <details>
        <summary>重新命名</summary>
        <input v-model.trim="nextId" aria-label="新 ID" :placeholder="node.id">
        <small v-if="typeof preview==='string'" class="bad">{{ preview }}</small>
        <template v-else-if="preview">
          <p>{{ node.id }} → {{ nextId }} · ID 與畫布位置</p>
          <small v-for="line in preview.changes">{{ line }}</small>
          <small class="bad" v-for="line in preview.warnings">{{ line }}</small>
          <button @click="emit('change',preview.text,nextId)">套用改名</button>
        </template>
      </details>
      <template v-if="node.type==='call'">
        <h3>HTTP Call</h3>
        <label>服務<input :value="node.service" :list="list+'-services'" placeholder="service-api" @change="update('service',($event.target as HTMLInputElement).value)"></label>
        <datalist :id="list+'-services'"><option v-for="s in new Set(graph.nodes.map(n=>n.service).filter(Boolean))" :value="s"/></datalist>
        <label>方法<select :value="node.method" @change="update('method',($event.target as HTMLSelectElement).value)">
          <option v-for="m in ['GET','POST','PUT','PATCH','DELETE','HEAD','OPTIONS']">{{ m }}</option>
        </select></label>
        <label>路徑<input :value="node.path" @change="update('path',($event.target as HTMLInputElement).value)"></label>
        <details>
          <summary>參數、標頭、本文、認證與逾時</summary>
          <small>YAML 或 JSON · 認證請用參照，勿填密鑰</small>
          <label v-for="k in advanced" :key="k">{{ k }}
            <textarea rows="2" :value="field(k)==null?'':stringify(field(k))" @change="configure(k,$event.target as HTMLTextAreaElement)"/>
          </label>
        </details>
      </template>
      <h3>Mapping · 輸入來源</h3>
      <datalist :id="list"><option v-for="n in graph.nodes.filter(n=>n!==node)" :value="output(n)"/></datalist>
      <label v-for="(value,k) in node.inputs" :key="k">{{ k }}
        <input :value="value" :list="list" placeholder="拖入或輸入來源" @dragover.prevent
          @drop.prevent="map(String(k),$event.dataTransfer!.getData('text/plain'))"
          @change="map(String(k),($event.target as HTMLInputElement).value.trim()||null)">
      </label>
      <form @submit.prevent="map(key,refText)">
        <input required v-model.trim="key" placeholder="輸入名稱" aria-label="輸入名稱">
        <input required v-model.trim="refText" :list="list" placeholder="來源欄位" aria-label="來源欄位">
        <button>＋ 對應</button>
      </form>
      <template v-if="node.type==='jq'">
        <h3>jq · {{ jq.length }} 字元</h3>
        <textarea aria-label="jq" v-model="jq" rows="8" spellcheck="false"/>
        <button class="primary" :disabled="!jq.trim()||jq===node.jq" @click="update('jq',jq)">套用 jq</button>
        <button @click="jq=node.jq??''">還原</button>
        <button @click="emit('play',jq)">jq Playground</button>
        <small>未套用內容離開節點後捨棄。TestSuite 使用已套用的 jq。</small>
      </template>
    </fieldset>
  </div>
</template>
