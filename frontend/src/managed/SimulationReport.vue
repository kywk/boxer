<script setup lang="ts">
import type { simulate } from './simulation'
type Run = ReturnType<typeof simulate>
defineProps<{ run?: Run; failure?: string; trace: Run['trace'] }>()
const results = { success: '成功', skipped: '略過', handled: '錯誤已處理', failed: '失敗', fallback: '使用預設值' }
</script>

<template>
  <p v-if="failure" class="warning" role="alert">{{ failure }}</p>
  <template v-if="run">
    <details><summary>入口與呼叫紀錄 · {{ run.calls.length }} 次</summary>
      <pre>{{ JSON.stringify({ request: run.request, calls: run.calls }, null, 2) }}</pre>
    </details>
    <strong>回應輸出 · HTTP {{ run.response.status }}</strong>
    <pre>{{ JSON.stringify(run.response, null, 2) }}</pre>
  </template>
  <details v-if="trace.length" open>
    <summary>執行軌跡 · {{ trace.length }} 筆</summary>
    <ol>
      <li v-for="(entry, i) in trace" :key="i">
        <strong>{{ entry.op }} · {{ entry.node }}</strong>　{{ results[entry.result] }}
        <code>{{ entry.location }} {{ entry.exit }} {{ entry.index == null ? '' : '索引 ' + entry.index }}</code>
        <p>開始 {{ entry.startMs }} ms · 耗時 {{ entry.durationMs }} ms
          <span v-if="entry.attempts"> · 嘗試 {{ entry.attempts }} 次</span>
        </p>
      </li>
    </ol>
  </details>
</template>

<style scoped>
ol { padding-left: 24px; max-height: 360px; overflow: auto; }
li { padding: 9px 0; border-bottom: 1px solid var(--line); }
</style>
