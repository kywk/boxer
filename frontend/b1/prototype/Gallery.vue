<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import Flow from './Flow.vue'
import { inspect } from './document'
import sample from './example.yaml?raw'
import { t } from '../i18n'
const source=shallowRef(sample)
const graph=computed(()=>inspect(source.value).graph!)
const selected=shallowRef(graph.value.nodes[0].id)
const drawer=shallowRef(false)
const tab=shallowRef('JSON')
</script>

<template>
  <section class="preview">
    <h1>{{ t('app.gallery') }}</h1>
    <nav>
      <button :title="t('gallery.toggleHint')" @click="drawer = !drawer">{{ t('gallery.toggleDrawer') }}</button>
      <button class="primary" aria-pressed="true">{{ t('gallery.selected') }}</button>
      <button disabled aria-busy="true">{{ t('gallery.loading') }}</button>
      <button disabled>{{ t('gallery.disabled') }}</button>
      <input :placeholder="t('gallery.focusHint')" :aria-label="t('gallery.focusDemo')">
      <input readonly :value="t('common.readOnly')" :aria-label="t('gallery.readOnlyDemo')">
      <select v-model="selected" :aria-label="t('gallery.node')"><option v-for="id in graph.nodes.map(n=>n.id)" :key="id">{{ id }}</option></select>
      <strong class="bad">✕ 503</strong><strong class="good">✓ 200</strong>
    </nav>
    <div class="workspace">
      <Flow v-model="selected" :graph="graph" :locked="false" :pinned="true" :status="{[selected]:t('gallery.retry')}" @change="source=$event" />
      <aside v-if="drawer"><button @click="drawer = false">{{ t('common.close') }}</button><h2>{{ selected }}</h2></aside>
    </div>
    <div class="tabs"><button v-for="id in ['JSON','YAML']" :key="id" :aria-pressed="tab === id" @click="tab = id">{{ id }}</button></div>
    <pre v-if="tab === 'JSON'">{{ JSON.stringify({ selected, links:graph.edges }, null, 2) }}</pre>
    <textarea v-else :aria-label="t('gallery.sampleEditor')" rows="5" :value="source" readonly />
  </section>
</template>
