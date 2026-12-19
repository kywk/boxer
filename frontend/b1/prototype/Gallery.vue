<script setup lang="ts">
import { shallowRef } from 'vue'
import Flow from './Flow.vue'
import { fields, type Field, type NodeId } from './document'

const selected = shallowRef<NodeId>('compose')
const links = shallowRef<readonly Field[]>(fields)
const drawer = shallowRef(false)
const tab = shallowRef('JSON')
function change(field: Field, on: boolean) {
  links.value = fields.filter(f => f === field ? on : links.value.includes(f))
}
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
      <select v-model="selected" aria-label="節點"><option v-for="id in [...fields,'compose','result']" :key="id">{{ id }}</option></select>
      <strong class="bad">✕ 503</strong><strong class="good">✓ 200</strong>
    </nav>
    <div class="workspace">
      <Flow v-model="selected" :links="links" :locked="false" :pinned="true" :status="{policies:'503 · 重試'}" @map="change" />
      <aside v-if="drawer"><button @click="drawer = false">關閉</button><h2>{{ selected }}</h2></aside>
    </div>
    <div class="tabs"><button v-for="id in ['JSON','YAML']" :key="id" :aria-pressed="tab === id" @click="tab = id">{{ id }}</button></div>
    <pre v-if="tab === 'JSON'">{{ JSON.stringify({ selected, links }, null, 2) }}</pre>
    <textarea v-else aria-label="範例編輯區" rows="5" value="kind: Composition" />
  </section>
</template>
