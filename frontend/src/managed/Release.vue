<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { request, type Binding, type Deployment, type Revision, type Draft } from './api'
import Evidence from './Evidence.vue'

const props = defineProps<{
  base: string; path: string; flowId: string; draft: Draft
  invalid: boolean; testing: boolean; dirty: boolean; canEdit: boolean; canPublish: boolean
}>()
const emit = defineEmits<{ binding: [state: Binding]; lock: [locked: boolean] }>()
const history = shallowRef<Revision[]>([])
const source = ref<number | null>(null)
interface Preview { planHash: string; revision: number; diagnostics?: unknown; affectedResources?: unknown; diff?: unknown }
const preview = shallowRef<Preview>()
const binding = shallowRef<Binding>()
const job = shallowRef<Deployment>()
const lookup = ref('')
const error = ref('')
const busy = ref(false)
const active = computed(() => binding.value?.activeRevision)
const disabled = computed(() => binding.value?.disabledRevision)
const activeHash = computed(() => history.value.find(r => r.revision === active.value)?.planHash)
const pending = computed(() => !!job.value && !['ACTIVE', 'DISABLED', 'FAILED'].includes(job.value.status))
const blocked = computed(() => {
  const state = binding.value
  if (!state || pending.value || state.controlPlaneDrift === 'DRIFTED') return true
  if (state.bindingStatus === 'UNBOUND') return !!(active.value || disabled.value)
  return state.bindingStatus === 'UNKNOWN' || state.controlPlaneDrift !== 'MATCH'
})
const unavailable = computed(() => busy.value || props.testing || props.dirty || blocked.value)
const key = 'boxer:job:' + props.path
const input = computed(() => source.value === null ? { draftVersion: props.draft.draftVersion } : { sourceRevision: source.value })
let timer: number | undefined
let disposed = false
let token = ''
watch([source, binding, () => props.invalid, () => props.draft, () => props.dirty], () => { preview.value = undefined }, { deep: true })
onUnmounted(() => { disposed = true; window.clearTimeout(timer) })

async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  emit('lock', true)
  error.value = ''
  try { await action() }
  catch (e) { error.value = String(e) }
  finally { busy.value = false; emit('lock', false) }
}
async function refresh() {
  binding.value = undefined
  const { data } = await request<Binding>(props.path)
  if (data.flowId !== props.flowId) throw new Error('流程不符')
  binding.value = data
  emit('binding', data)
  source.value = data.disabledRevision ?? null
  history.value = (await request<Revision[]>(props.path + '/revisions')).data
}
async function validate() {
  preview.value = undefined
  const result = await request<Preview>(props.path + '/validate', { ...input.value, target: 'kong' })
  token = crypto.randomUUID()
  preview.value = result.data
}
const deploymentPath = (id: string) => props.base + '/deployments/' + encodeURIComponent(id)

async function poll(id = job.value?.deploymentId) {
  if (!id || disposed) return
  const { data } = await request<Deployment>(deploymentPath(id))
  if (disposed) return
  if (data.flowId !== props.flowId || data.deploymentId !== id) throw new Error('部署不屬於此流程')
  window.clearTimeout(timer)
  job.value = data
  lookup.value = ''
  if (!pending.value) {
    sessionStorage.removeItem(key)
    // 歷史部署的結果不代表目前線上版本。
    await refresh()
    return
  }
  preview.value = undefined
  sessionStorage.setItem(key, id)
  if (['QUEUED', 'APPLYING', 'CP_ACCEPTED', 'SYNCING'].includes(data.status)) {
    timer = window.setTimeout(() => run(poll), 1500)
  }
}
async function reconcile() {
  const current = job.value
  if (!props.canPublish || !current?.operation || !['PARTIAL', 'UNKNOWN'].includes(current.status)) return
  if (!confirm('重新查證可能再次套用 ' + current.operation + ' v' + current.revision + '，影響此端點流量。繼續？')) return
  await request(deploymentPath(current.deploymentId) + '/reconcile', {})
  await poll()
}
async function track(data: Deployment, operation: string) {
  preview.value = undefined
  job.value = { ...data, operation }
  binding.value = undefined
  sessionStorage.setItem(key, data.deploymentId)
  await poll()
}
async function disable() {
  if (!props.canPublish || blocked.value || !active.value || props.dirty || props.testing) return
  const revision = active.value
  if (!confirm('確認停用流程 ' + props.flowId + ' 的線上 v' + revision + '？將隔離專屬路由，原請求將無法使用此端點。保留外掛與版本，須等所有節點查證完成。')) return
  const { data } = await request<Deployment>(props.path + '/disable',
    { expectedActiveRevision: revision }, { 'Idempotency-Key': crypto.randomUUID() })
  await track(data, 'DISABLE')
}
async function publish() {
  if (!props.canPublish || !preview.value?.planHash || blocked.value || props.dirty || props.testing) return
  if (disabled.value && source.value !== disabled.value) return
  const { data } = await request<Deployment>(props.path + '/deployments', {
    ...input.value, expectedActiveRevision: active.value ?? null, planHash: preview.value.planHash,
  }, { 'Idempotency-Key': token })
  await track(data, 'PUBLISH')
}
onMounted(() => run(async () => {
  const id = sessionStorage.getItem(key)
  if (!id) return refresh()
  job.value = { deploymentId: id, flowId: props.flowId, status: 'UNKNOWN', revision: 0 }
  await poll()
}))
</script>

<template>
  <section class="stack">
    <h2>路由與部署</h2>
    <p v-if="error" class="warning" role="alert">{{ error }}</p>
    <p v-if="binding">綁定 {{ binding.bindingStatus }} · 控制平面漂移 {{ binding.controlPlaneDrift }}</p>
    <p v-if="blocked" class="warning">尚未確認路由狀態，暫停發布與停用。請核對漂移或查詢部署證據。</p>
    <button :disabled="busy || testing" @click="run(refresh)">重新檢查漂移</button>
    <div v-if="job" class="notice stack" role="status">
      <strong>{{ job.operation }} {{ job.revision ? 'v' + job.revision : '' }} · {{ job.status }}</strong>
      <code>{{ job.deploymentId }}</code>
      <p v-if="job.attempt">第 {{ job.attempt }} 次嘗試</p>
      <code v-if="job.planHash">計畫 {{ job.planHash }}</code>
      <Evidence :nodes="job.nodes" />
      <button v-if="canPublish && job.operation && ['PARTIAL', 'UNKNOWN'].includes(job.status)" :disabled="busy || testing"
        @click="run(reconcile)">重新查證部署</button>
      <button v-if="pending" :disabled="busy || testing" @click="run(poll)">重新查詢進度</button>
    </div>
    <form v-if="!pending || !job?.operation" class="row" @submit.prevent="run(() => poll(lookup))">
      <input v-model.trim="lookup" class="grow" aria-label="部署 ID" placeholder="部署 ID" :disabled="busy" required />
      <button :disabled="busy || testing || !lookup">查詢部署</button>
    </form>
    <template v-if="canPublish && active">
      <p>停用只適用 Boxer 專屬路由。既有平台路由須由原管理者處理，請勿直接關閉外掛。</p>
      <button :disabled="unavailable" @click="run(disable)">停用端點 v{{ active }}…</button>
    </template>
    <h2>版本與發布</h2>
    <label>發布來源
      <select v-model="source" :disabled="busy || blocked || !!disabled">
        <option :value="null">草稿 #{{ draft.draftVersion }}</option>
        <option v-for="r in history" :key="r.revision" :value="r.revision" :disabled="r.revision === active">
          v{{ r.revision }} · {{ r.revision === active ? '線上' : r.revision === disabled ? '已停用' : '回滾' }} · {{ r.planHash.slice(0, 10) }}
        </option>
      </select>
    </label>
    <p v-if="dirty">請先儲存草稿，再驗證發布內容。</p>
    <button v-if="canEdit" :disabled="(invalid && source === null) || unavailable" @click="run(validate)">
      {{ disabled ? '驗證恢復版本' : '驗證與查看差異' }}
    </button>
    <div v-if="preview" class="stack notice">
      <strong>{{ disabled ? '恢復 v' + disabled : active ? '更新線上 v' + active : '啟用路由與 Boxer 實例' }} → 新版 v{{ preview.revision }}</strong>
      <code v-if="activeHash">− {{ activeHash }}</code>
      <code>＋ {{ preview.planHash }}</code>
      <pre>{{ JSON.stringify({
        diff: preview.diff, resources: preview.affectedResources, diagnostics: preview.diagnostics
      }, null, 2) }}</pre>
      <p>{{ disabled ? '恢復將重新開放原路由流量，保留目前草稿。' : source ? '回滾會建立新版本，保留目前草稿。' : '發布後由 Boxer 直接回應符合路由的請求。' }}</p>
      <button v-if="canPublish" class="primary" :disabled="unavailable || !preview.planHash" @click="run(publish)">
        {{ disabled ? '確認恢復' : source ? '確認回滾' : '確認發布' }}
      </button>
      <p v-else>需要 Publisher 權限才能發布。</p>
    </div>
  </section>
</template>
