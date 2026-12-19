<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import Flow from './Flow.vue'
import { inspect } from './document'
import sample from './example.yaml?raw'
const source=shallowRef(sample)
const graph=computed(()=>inspect(source.value).graph!)
const selected=shallowRef(graph.value.nodes[0].id)
const drawer=shallowRef(false)
const tab=shallowRef('JSON')
</script>

<template>
  <section class="preview">
    <h1>元件展示</h1>
    <nav>
      <button title="展開節點資訊" @click="drawer = !drawer">切換抽屜</button>
      <button class="primary" aria-pressed="true">已選取</button>
      <button disabled aria-busy="true">載入中…</button>
      <button disabled>停用</button>
      <input placeholder="按 Tab 檢查焦點" aria-label="焦點示範">
      <input readonly value="唯讀" aria-label="唯讀示範">
      <select v-model="selected" aria-label="節點"><option v-for="id in graph.nodes.map(n=>n.id)" :key="id">{{ id }}</option></select>
      <strong class="bad">✕ 503</strong><strong class="good">✓ 200</strong>
    </nav>
    <div class="workspace">
      <Flow v-model="selected" :graph="graph" :locked="false" :pinned="true" :status="{[selected]:'503 · 重試'}" @change="source=$event" />
      <aside v-if="drawer"><button @click="drawer = false">關閉</button><h2>{{ selected }}</h2></aside>
    </div>
    <div class="tabs"><button v-for="id in ['JSON','YAML']" :key="id" :aria-pressed="tab === id" @click="tab = id">{{ id }}</button></div>
    <pre v-if="tab === 'JSON'">{{ JSON.stringify({ selected, links:graph.edges }, null, 2) }}</pre>
    <textarea v-else aria-label="範例編輯區" rows="5" :value="source" readonly />
  </section>
</template>
