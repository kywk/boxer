<script setup lang="ts">
import { shallowRef } from 'vue'
import { request, type AuditEvent } from './api'
import Evidence from './Evidence.vue'

const props = defineProps<{ base: string; flowId: string }>()
const events = shallowRef<AuditEvent[]>([])
const busy = shallowRef(false)
const error = shallowRef('')
const more = shallowRef(false)
const loaded = shallowRef(false)

async function load(append = false) {
  busy.value = true
  error.value = ''
  const query = new URLSearchParams({ flowId: props.flowId, limit: '10' })
  if (append) query.set('cursor', String(events.value.at(-1)!.cursor))
  try {
    const { data } = await request<AuditEvent[]>(props.base + '/audit-events?' + query)
    events.value = append ? events.value.concat(data) : data
    more.value = data.length === 10
    loaded.value = true
  } catch (e) { error.value = String(e) }
  finally { busy.value = false }
}
</script>

<template>
  <section class="stack">
    <button :disabled="busy" @click="load()">{{ loaded ? '更新' : '查詢' }}流程稽核紀錄</button>
    <p v-if="error" class="warning" role="alert">{{ error }}</p>
    <p v-if="loaded && !events.length">尚無紀錄。</p>
    <details v-for="event in events" :key="event.cursor">
      <summary>v{{ event.revision }} · {{ event.operation }} · {{ event.status }} · {{ event.actor }}</summary>
      <code>{{ event.recordedAt }}</code>
      <code>{{ event.deploymentId }}</code>
      <Evidence :nodes="event.nodes" />
    </details>
    <button v-if="more" :disabled="busy" @click="load(true)">更早的紀錄</button>
  </section>
</template>
