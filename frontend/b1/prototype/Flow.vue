<script setup lang="ts">
import { shallowRef } from 'vue'
import { fields, type Field, type NodeId } from './document'

defineProps<{ links: readonly Field[], locked: boolean, pinned: boolean, status: Partial<Record<NodeId,string>> }>()
const selected = defineModel<NodeId>({ required: true })
const emit = defineEmits<{ map: [field: Field, connected: boolean] }>()
const zoom = shallowRef(100)
const dragging = shallowRef<Field>()
const warning = shallowRef('')
function drop(event: DragEvent, target: Field) {
  if (dragging.value !== target || event.dataTransfer?.getData('text/plain') !== target + '.body') {
    warning.value = '來源不符，請對應同名欄位'
    return
  }
  warning.value = ''
  emit('map', target, true)
}
</script>

<template>
  <div class="canvas">
    <div class="tools">
      <button aria-label="縮小" @click="zoom = Math.max(40, zoom - 10)">−</button>
      <button @click="zoom = 100">{{ zoom }}%</button>
      <button aria-label="放大" @click="zoom = Math.min(160, zoom + 10)">＋</button>
      <small role="status">{{ warning || '拖曳 .body 至同名輸入，或點選輸入切換對應' }}</small>
    </div>
    <div class="scroll">
      <div class="diagram" :style="{ zoom: zoom / 100 }">
        <svg width="738" height="344" aria-hidden="true">
          <path v-for="(field, i) in fields" :key="field" :class="{ missing: !links.includes(field) }"
            :d="'M220 ' + (108 + i*174) + ' C275 ' + (108 + i*174) + ' 250 ' + (162+i*40) + ' 308 ' + (162+i*40)" />
          <path d="M502 177 H566" />
        </svg>
        <article v-for="(field, i) in fields" :key="field" class="node call"
          :class="{ chosen: selected === field }" :style="{ top: (20 + i*174) + 'px' }">
          <button class="title" @click="selected = field">↗　{{ field }} <small>{{ i ? '保單' : '客戶' }}</small></button>
          <small>GET · {{ i ? 'policy-api' : 'customer-api' }}</small>
          <button class="port" :disabled="locked" :draggable="!locked"
            @dragstart="dragging = field; $event.dataTransfer?.setData('text/plain', field + '.body')"
            @dragend="dragging = undefined" @click="emit('map', field, true)">⠿ {{ field }}.body ●</button>
          <small>{{ !i && pinned ? '⚑ Pin · 合成資料' : status[field] || '待執行' }}</small>
        </article>
        <article class="node transform" :class="{ chosen: selected === 'compose' }">
          <button class="title" @click="selected = 'compose'">ƒ　compose <small>jq</small></button>
          <button v-for="field in fields" :key="field" class="target" :disabled="locked"
            :class="{ hover: dragging === field, bad: !links.includes(field) }"
            @dragover.prevent @drop.prevent="drop($event, field)" @click="emit('map', field, !links.includes(field))">
            {{ links.includes(field) ? '●' : '＋' }} {{ field }} {{ links.includes(field) ? '✓' : '待對應' }}
          </button>
          <small>{{ status.compose || 'single' }}</small>
        </article>
        <article class="node result" :class="{ chosen: selected === 'result' }">
          <button class="title" @click="selected = 'result'">⇥　result</button>
          <small>{{ status.result || '200 · JSON' }}</small>
        </article>
      </div>
    </div>
  </div>
</template>
