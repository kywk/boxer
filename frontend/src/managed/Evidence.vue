<script setup lang="ts">
import type { Observation } from './api'
defineProps<{ nodes?: Observation[] }>()
</script>

<template>
  <div v-if="nodes?.length" class="stack">
    <div v-for="n in nodes" :key="n.node">
      <strong>節點 {{ n.node }} · {{ n.status }}</strong>
      <span v-if="n.httpStatus"> · HTTP {{ n.httpStatus }}</span>
      <code>{{ n.observedAt || '無觀測時間' }}</code>
      <code v-if="n.planHash">{{ n.planHash }}</code>
    </div>
  </div>
  <p v-else>尚無節點證據。</p>
</template>
