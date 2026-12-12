<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { request, type Deployment, type Revision, type Draft } from './api'

const props = defineProps<{
  base: string; path: string; active: number | null; draft: Draft
  invalid: boolean; testing: boolean; dirty: boolean; canEdit: boolean; canPublish: boolean
}>()
const emit = defineEmits<{ activated: [revision: number]; lock: [locked: boolean] }>()
const history = ref<Revision[]>([])
const source = shallowRef<number | null>(null)
interface Preview { planHash: string; diagnostics?: unknown; affectedResources?: unknown; diff?: unknown }
const preview = ref<Preview>()
const job = ref<Deployment>()
const error = shallowRef('')
const busy = shallowRef(false)
const activeHash = computed(() => history.value.find(r => r.revision === props.active)?.planHash)
const blocked = computed(() => !!job.value && !['ACTIVE', 'FAILED'].includes(job.value.status))
const key = 'boxer:job:' + props.path
const input = computed(() => source.value === null ? { draftVersion: props.draft.draftVersion } : { sourceRevision: source.value })
let timer: number | undefined
let disposed = false
let token = ''
watch([source, () => props.invalid, () => props.draft, () => props.dirty], () => { preview.value = undefined }, { deep: true })
watch(busy, value => emit('lock', value))
onUnmounted(() => { disposed = true; window.clearTimeout(timer) })

async function run(action: () => Promise<void>) {
  busy.value = true
  error.value = ''
  try { await action() }
  catch (e) { error.value = String(e) }
  finally { busy.value = false }
}
async function versions() {
  history.value = (await request<Revision[]>(props.path + '/revisions')).data
}
async function validate() {
  preview.value = undefined
  const result = await request<Preview>(
    props.path + '/validate', { ...input.value, target: 'kong' })
  preview.value = result.data
  token = crypto.randomUUID()
}
async function poll() {
  window.clearTimeout(timer)
  const id = job.value?.deploymentId
  if (!id || disposed) return
  job.value = (await request<Deployment>(props.base + '/deployments/' + encodeURIComponent(id))).data
  if (disposed) return
  if (job.value.status === 'ACTIVE') {
    emit('activated', job.value.revision)
    source.value = null
  }
  if (!blocked.value) {
    sessionStorage.removeItem(key)
    await versions()
  } else if (['QUEUED', 'APPLYING', 'CP_ACCEPTED', 'SYNCING'].includes(job.value.status)) {
    timer = window.setTimeout(() => run(poll), 1500)
  }
}
async function reconcile() {
  if (!props.canPublish || !job.value) return
  await request(props.base + '/deployments/' + encodeURIComponent(job.value.deploymentId) + '/reconcile', {})
  await poll()
}
async function publish() {
  if (!preview.value?.planHash || blocked.value || props.dirty) return
  const { data } = await request<Deployment>(props.path + '/deployments', {
    ...input.value, expectedActiveRevision: props.active || null, planHash: preview.value.planHash,
  }, { 'Idempotency-Key': token })
  preview.value = undefined
  job.value = data
  sessionStorage.setItem(key, data.deploymentId)
  await poll()
}
onMounted(() => run(async () => {
  const id = sessionStorage.getItem(key)
  if (id) {
    job.value = { deploymentId: id, status: 'UNKNOWN', revision: 0 }
    await poll()
    if (!blocked.value) return
  }
  await versions()
}))
</script>

<template>
  <section class="stack">
    <h2>版本與發布</h2>
    <p v-if="error" class="warning" role="alert">{{ error }}</p>
    <div v-if="job" class="notice stack" role="status">
      <strong>部署 {{ job.revision ? 'v' + job.revision : '' }} · {{ job.status }}</strong>
      <code>{{ job.deploymentId }}</code>
      <pre v-if="job.nodes || job.error">{{ JSON.stringify(job.error || job.nodes, null, 2) }}</pre>
      <p v-if="blocked">尚未確認全部節點生效，暫停新發布。</p>
      <button v-if="canPublish && ['PARTIAL', 'UNKNOWN'].includes(job.status)" :disabled="busy"
        @click="run(reconcile)">重新查證部署</button>
      <button v-if="blocked" :disabled="busy" @click="run(poll)">重新查詢進度</button>
    </div>
    <label>發布來源
      <select v-model="source" :disabled="busy || blocked">
        <option :value="null">草稿 #{{ draft.draftVersion }}</option>
        <option v-for="r in history" :key="r.revision" :value="r.revision" :disabled="r.revision === active">
          v{{ r.revision }} · {{ r.revision === active ? '線上' : '回滾' }} · {{ r.planHash.slice(0, 10) }}
        </option>
      </select>
    </label>
    <p v-if="dirty">請先儲存草稿，再驗證發布內容。</p>
    <button v-if="canEdit" :disabled="(invalid && source === null) || testing || dirty || busy || blocked" @click="run(validate)">驗證與查看差異</button>
    <div v-if="preview" class="stack notice">
      <strong>{{ active ? '更新線上 v' + active : '新增專屬路由與 Boxer 實例' }} → {{ source ? '重發 v' + source : '草稿 #' + draft.draftVersion }}</strong>
      <code v-if="activeHash">− {{ activeHash }}</code>
      <code>＋ {{ preview.planHash }}</code>
      <pre v-if="preview.diff || preview.affectedResources || preview.diagnostics">{{ JSON.stringify({
        diff: preview.diff, resources: preview.affectedResources, diagnostics: preview.diagnostics
      }, null, 2) }}</pre>
      <p>{{ source ? '回滾會建立新版本，保留目前草稿。' : '發布後由 Boxer 直接回應符合路由的請求。' }}</p>
      <button v-if="canPublish" class="primary" :disabled="testing || busy || !preview.planHash" @click="run(publish)">
        {{ source ? '確認回滾' : '確認發布' }}
      </button>
      <p v-else>需要 Publisher 權限才能發布。</p>
    </div>
  </section>
</template>
