<script setup lang="ts">
import type { Draft } from './api'
import ValueInput from './ValueInput.vue'

const step = defineModel<Draft['steps'][number]>({ required: true })
function toggle(event: Event) {
  if ((event.target as HTMLSelectElement).value === 'optional') step.value.optional = true
  else {
    delete step.value.optional
    delete step.value.fallback
  }
}
function number(event: Event) {
  return (event.target as HTMLInputElement).valueAsNumber || undefined
}
</script>

<template>
  <details :open="!!(step.optional || step.maxAttempts || step.timeoutMs || step.delayMs)">
    <summary>呼叫政策 · {{ step.optional ? '選用' : '必要' }} · 最多 {{ step.maxAttempts || 1 }} 次</summary>
    <div class="stack policy">
      <label>失敗處理
        <select :value="step.optional ? 'optional' : 'required'" @change="toggle">
          <option value="required">必要 · 交給錯誤分支</option>
          <option value="optional">選用 · 回傳預設值</option>
        </select>
      </label>
      <ValueInput v-if="step.optional" v-model="step.fallback" json-only label="預設值 JSON" />
      <label>嘗試次數（含首次）
        <select :value="step.maxAttempts || ''" @change="step.maxAttempts = Number(($event.target as HTMLSelectElement).value) || undefined">
          <option value="">預設 1 次</option>
          <option v-for="n in 3" :key="n" :value="n">{{ n }} 次</option>
        </select>
      </label>
      <div class="row">
        <label class="grow">單次逾時 (ms)<input type="number" min="0" max="3000" placeholder="3000" :value="step.timeoutMs || ''" @input="step.timeoutMs = number($event)" /></label>
        <label class="grow">重試間隔 (ms)<input type="number" min="0" max="1000" placeholder="100" :value="step.delayMs || ''" @input="step.delayMs = number($event)" /></label>
      </div>
      <p>填 0 或留空使用預設值。選用呼叫不可搭配節點錯誤分支。</p>
    </div>
  </details>
</template>

<style scoped>
.policy { margin-top: 12px; }
</style>
