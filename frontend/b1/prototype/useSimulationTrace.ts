import { computed, shallowRef, watch, type ComputedRef } from 'vue'
import type { Graph } from './document.ts'
import { simulate } from './trace.ts'
import { t } from '../i18n/index.ts'

export function useSimulationTrace(graph: ComputedRef<Graph>, blocked: ComputedRef<boolean>, issue: () => string | undefined) {
  const breakpoint = shallowRef('')
  const pinned = shallowRef(false)
  const retry = shallowRef(true)
  const showTrace = shallowRef(true)
  const events = shallowRef<ReturnType<typeof simulate>>([])
  const scale = computed(()=>Math.max(1,...events.value.map(e=>e.start+e.duration))/100)
  const cursor = shallowRef(-1)
  const signature = computed(() => JSON.stringify([issue(),graph.value.semantics, pinned.value, retry.value]))
  const lastRun = shallowRef('')
  const stale = computed(() => !!events.value.length && signature.value !== lastRun.value)
  const status = computed(() => {
    const result: Record<string,string> = Object.create(null)
    for (const row of events.value) result[row.node] = t('trace.status', { label: row.label, duration: row.duration })
    return stale.value ? {} : result
  })
  function run(step: boolean) {
    if (blocked.value) return
    const all = simulate(graph.value,pinned.value, retry.value)
    const start = stale.value || events.value.length >= all.length ? 0 : events.value.length
    const stop = all.findIndex((row,i)=>i>=start && row.node===breakpoint.value)
    events.value = all.slice(0,step ? start+1 : stop<0 ? all.length : stop+1)
    if (!events.value.length) return
    lastRun.value = signature.value
    showTrace.value = true
    cursor.value = events.value.length - 1
    return events.value[cursor.value]!.node
  }

  function resetTrace() {
    pinned.value = false
    retry.value = true
    cursor.value = -1
    events.value = []
    breakpoint.value = ''
    lastRun.value = ''
  }
  watch(graph, () => {
    if (!graph.value.positions.has(breakpoint.value)) breakpoint.value = ''
  })

  return {
    breakpoint, pinned, retry, showTrace, events, scale, cursor, stale, status, run, resetTrace,
  }
}
