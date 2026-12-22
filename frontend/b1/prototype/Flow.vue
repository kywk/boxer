<script setup lang="ts">
import { computed, shallowRef, useTemplateRef, nextTick, onMounted } from 'vue'
import { output, library, targets, names, rows, type Graph, type Kind, type Point, type Step } from './document'
import { t } from '../i18n'

const {graph,locked} = defineProps<{graph:Graph, marks?:string[], locked:boolean, pinned:boolean, status:Record<string,string>}>()
const selected = defineModel<string>({required:true})
const emit = defineEmits<{change:[text:string,id?:string], error:[message:string], commands:[],toggle:[id:string]}>()
const scroll = useTemplateRef('scroll')
const diagram = useTemplateRef('diagram')
const zoom = shallowRef(1)
const custom=shallowRef('')
const pending = shallowRef('')
const filters = ['all','data','control','related'] as const
const filter = shallowRef<typeof filters[number]>('all')
const moving = shallowRef<{id:string,p:Point}>()
const folded = shallowRef(new Set<string>())
const point = (id:string) => moving.value?.id===id ? moving.value.p : graph.positions.get(id)!
const size = computed(() => ({
  width: Math.max(360,...graph.nodes.map(n => point(n.id).x+250)),
  height: Math.max(320,...graph.nodes.map(n => point(n.id).y+180+34*rows(n))),
}))
const visible = computed(() => graph.edges.filter(e => filter.value==='all' ||
  (filter.value==='related' ? [e.from,e.to].includes(selected.value) : e.control ? filter.value==='control':filter.value==='data')))
function curve(e:Graph['edges'][number]) {
  const a=point(e.from), b=point(e.to)
  const n=graph.nodes.find(n=>n.id===e.to)!
  const inputs=Object.keys(n.inputs ?? {})
  const row=e.target===undefined?inputs.indexOf(e.key):inputs.length+e.target
  const x=a.x+210, y=a.y+(folded.value.has(e.from)?24:80)
  const end=b.y+(folded.value.has(e.to)||row<0?24:114+row*34)
  const d=Math.max(42,Math.abs(b.x-x)/2)
  return `M${x} ${y} C${x+d} ${y} ${b.x-d} ${end} ${b.x} ${end}`
}
onMounted(()=>{if (scroll.value?.clientWidth) fit()})
function fit() {
  if (!scroll.value?.clientWidth) return
  const el=scroll.value!
  zoom.value=Math.min(1,el.clientWidth/size.value.width,el.clientHeight/size.value.height)
  el.scrollTo(0,0)
}
function reveal(id:string) {
  const p=point(id)
  if (p) scroll.value?.scrollTo({left:(p.x-36)*zoom.value,top:(p.y-36)*zoom.value})
}
function drag(e:PointerEvent,id?:string) {
  if (e.button || (id && locked)) return
  const el=e.currentTarget as HTMLElement
  const box=scroll.value!
  const origin=id?point(id):{x:box.scrollLeft,y:box.scrollTop}
  el.setPointerCapture(e.pointerId)
  const snap=(v:number)=>Math.max(0,Math.round(v/16)*16)
  el.onpointermove=event=>{
    const dx=event.clientX-e.clientX, dy=event.clientY-e.clientY
    if (!id) return box.scrollTo(origin.x-dx,origin.y-dy)
    if (Math.abs(dx)+Math.abs(dy)>4) moving.value={id,p:{x:snap(origin.x+dx/zoom.value),y:snap(origin.y+dy/zoom.value)}}
  }
  el.onlostpointercapture=()=>{
    if (id && moving.value && !locked) emit('change',graph.move(new Map([[id,moving.value.p]])))
    moving.value=undefined
    el.onpointermove=el.onlostpointercapture=null
  }
  el.onpointercancel=()=>moving.value=undefined
}
function connect(n:Step,key:string,ref=pending.value) {
  if (locked) return
  try {
    const source = graph.nodes.find(s=>s.id===key)
    const value=ref || (n.inputs?.[key]?null:source?output(source):'')
    if (value==='') throw Error(t('flow.needPort'))
    emit('change',graph.map(n.id,key,value),n.id)
  } catch (err) { emit('error',String(err)) }
  pending.value=''
}
function connectChoice(n:Step,i:number,ref=pending.value) {
  if (locked) return
  if (!ref) {selected.value=n.id;return}
  try {emit('change',graph.connectTarget(n.id,i,ref),n.id)}
  catch(e){emit('error',String(e))}
  pending.value=''
}
function choose(n:Step) {
  const target=graph.nodes.find(node=>node.id===selected.value)
  if (target && target.inputs?.[n.id]===null) connect(target,n.id,output(n))
  else pending.value=pending.value===output(n)?'':output(n)
}
function add(kind:string,e?:DragEvent) {
  if (locked || (e && !Object.hasOwn(library,kind))) return
  const rect=diagram.value!.getBoundingClientRect()
  const p=e?{x:Math.max(0,(e.clientX-rect.left)/zoom.value-100),y:Math.max(0,(e.clientY-rect.top)/zoom.value-20)}
    :{x:32,y:graph.nodes.length?size.value.height:32}
  let result
  try { result=graph.add(kind,{x:Math.round(p.x),y:Math.round(p.y)}) } catch (error) { emit('error',String(error)); return }
  emit('change',result.text,result.id)
  nextTick(()=>reveal(result.id))
}
defineExpose({add,reveal,fit})
</script>

<template>
  <div class="canvas" @contextmenu.prevent="emit('commands')" @keydown.esc="pending=''">
    <div class="tools">
      <button v-for="kind in (['call','jq','response'] as const)" :key="kind" :disabled="locked" :draggable="!locked"
        @dragstart="$event.dataTransfer?.setData('boxer/kind',kind)" @click="add(kind)">＋ {{ names[kind] }}</button>
      <select :aria-label="t('flow.addControl')" :disabled="locked" @change="add(($event.target as HTMLSelectElement).value); ($event.target as HTMLSelectElement).selectedIndex=0">
        <option disabled selected>{{ t('flow.controlOption') }}</option>
        <option v-for="kind in (['branch','switch','merge'] as const)" :value="kind">{{ names[kind] }}</option>
      </select>
      <details class="custom">
        <summary>{{ t('flow.otherTypes') }}</summary>
        <form @submit.prevent="add(custom.trim())">
          <input v-model="custom" required :aria-label="t('flow.nodeType')" placeholder="type">
          <button :disabled="locked">{{ t('common.add') }}</button>
        </form>
      </details>
      <span class="fill"/>
      <button :aria-label="t('flow.zoomOut')" @click="zoom=Math.max(.2,zoom-.1)">−</button>
      <button @click="zoom=1">{{ Math.round(zoom*100) }}%</button>
      <button :aria-label="t('flow.zoomIn')" @click="zoom=Math.min(2,zoom+.1)">＋</button>
      <button @click="fit">{{ t('flow.fit') }}</button>
      <select :aria-label="t('flow.edgeFilter')" v-model="filter"><option v-for="f in filters" :key="f" :value="f">{{ t(`flow.filter.${f}`) }}</option></select>
    </div>
    <small class="hint" role="status">{{ pending ? t('flow.pendingHint',{port:pending}) : t('flow.hint') }}</small>
    <div class="scroll" ref="scroll" @dragover.prevent @drop.prevent="add($event.dataTransfer?.getData('boxer/kind') as Kind,$event)">
      <div class="diagram" ref="diagram" :style="{zoom,width:size.width+'px',height:size.height+'px'}" @pointerdown.self="drag($event)">
        <svg :width="size.width" :height="size.height" aria-hidden="true">
          <path v-for="e in visible" :key="JSON.stringify(e)" :class="{control:e.control,related:e.to===selected||e.from===selected}" :d="curve(e)"/>
        </svg>
        <article v-for="n in graph.nodes" :key="n.id" class="node"
          :class="{chosen:selected===n.id,transform:n.type==='jq',result:n.type==='response'}"
          :style="{left:point(n.id).x+'px',top:point(n.id).y+'px'}">
          <div class="heading">
            <input v-if="marks" type="checkbox" :aria-label="t('flow.multiSelect',{id:n.id})" :checked="marks.includes(n.id)" @change="emit('toggle',n.id)">
            <button class="title" :title="n.id" @pointerdown="drag($event,n.id)" @click="selected=n.id">{{ n.id }}</button>
            <button :aria-label="t('flow.fold',{id:n.id})" @click="folded=new Set(folded.has(n.id)?[...folded].filter(id=>id!==n.id):[...folded,n.id])">{{ folded.has(n.id)?'＋':'−' }}</button>
          </div>
          <template v-if="!folded.has(n.id)">
            <small>{{ n.method || names[n.type as Kind] || n.type }} · {{ n.service || n.status || n.path || n.mode || n.jq || 'JSON' }}</small>
            <button class="port" :disabled="locked" :draggable="!locked" :aria-pressed="pending===output(n)"
              @dragstart="pending=output(n); $event.dataTransfer?.setData('text/plain',pending)" @dragend="pending=''" @click="choose(n)">⠿ {{ output(n) }} ●</button>
            <button v-for="(ref,key) in n.inputs" :key="key" class="target" :disabled="locked" :title="String(ref??t('flow.unmapped'))"
              :class="{hover:pending && !pending.startsWith(n.id+'.') && pending!==n.id,bad:!ref}"
              @dragover.prevent @drop.prevent.stop="connect(n,String(key),$event.dataTransfer?.getData('text/plain'))"
              @click="connect(n,String(key))">{{ ref?'●':'＋' }} {{ key }} · {{ ref || t('flow.unmapped') }}</button>
            <button v-for="(target,i) in targets(n)" :key="i" class="target choice" :disabled="locked" :title="target.ref"
              @dragover.prevent @drop.prevent="connectChoice(n,i,$event.dataTransfer?.getData('text/plain'))"
              @click="connectChoice(n,i)"><b>{{ target.label }}</b> · {{ target.ref || t('flow.chooseSource') }}</button>
            <button v-if="pending && pending!==output(n) && !(n.type==='merge' && n.mode!=='named')" class="target" :disabled="locked"
              @dragover.prevent @drop.prevent.stop="connect(n,pending.split('.')[0])" @click="connect(n,pending.split('.')[0])">{{ t('flow.newInput') }}</button>
            <small>{{ pinned && n===graph.nodes.find(s=>s.type==='call')?t('flow.demoPin'):status[n.id] || t('editor.pending') }}</small>
          </template>
        </article>
      </div>
    </div>
  </div>
</template>
