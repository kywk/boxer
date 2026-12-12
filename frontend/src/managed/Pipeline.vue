<script setup lang="ts">
import { computed, reactive } from 'vue'
import { VueFlow, Handle, Position, MarkerType, type Node } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import type { Draft, Operation } from './api'

const props = defineProps<{ draft: Draft; operations: Operation[]; editable: boolean }>()
const selection = defineModel<number>({ required: true })
const positions = reactive<Record<string, { x: number; y: number }>>({})
const nodes = computed<Node[]>(() => {
  const { trigger, steps, response } = props.draft
  return [
    { title: '請求入口', detail: trigger.method + ' ' + trigger.path },
    ...steps.map(step => {
      const op = props.operations.find(item => item.id === step.operationRef)
      return { title: step.id, detail: op ? op.method + ' ' + op.path : '請選擇核准操作' }
    }),
    { title: '回應 ' + response.status, detail: Object.keys(response.body).join(' · ') || '設定欄位' },
  ].map((data, index) => ({
    id: String(index), type: 'stage', data,
    position: positions[index] ?? { x: 0, y: index * 136 },
  }))
})
const edges = computed(() => nodes.value.slice(1).map(({ id }, i) => ({
  id: 'link-' + id, source: String(i), target: id, type: 'smoothstep',
  markerEnd: MarkerType.ArrowClosed, style: { stroke: '#6585a5', strokeWidth: 2 },
})))
</script>

<template>
  <div class="pipeline">
    <VueFlow :nodes="nodes" :edges="edges" fit-view-on-init :max-zoom="1.35" :min-zoom="0.25"
      :nodes-draggable="editable" :nodes-connectable="false" :delete-key-code="null"
      @node-click="selection = Number($event.node.id)"
      @node-drag-stop="positions[$event.node.id] = { ...$event.node.position }">
      <Background pattern-color="#aabed1" :gap="20" />
      <Controls :show-interactive="false" />
      <template #node-stage="{ id, data }">
        <Handle v-if="id !== '0'" type="target" :position="Position.Top" />
        <button class="stage" :class="{ chosen: selection === Number(id) }" @click="selection = Number(id)">
          <b>{{ String(Number(id) + 1).padStart(2, '0') }}</b>
          <span><strong>{{ data.title }}</strong><code>{{ data.detail }}</code></span>
        </button>
        <Handle v-if="Number(id) < nodes.length - 1" type="source" :position="Position.Bottom" />
      </template>
    </VueFlow>
  </div>
</template>
