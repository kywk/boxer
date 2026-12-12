<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { request, type Service, type Profile } from './api'

const props = defineProps<{ base: string; admin: boolean }>()
const emit = defineEmits<{ changed: [boolean]; busy: [boolean] }>()
const services = ref<Service[]>([])
const profiles = ref<Profile[]>([])
const profileError = ref('')
const serviceId = ref('')
const current = computed(() => services.value.find(s => s.id === serviceId.value))
const endpoint = computed(() => props.base + '/services/' + encodeURIComponent(serviceId.value))
const service = ref({ id: '', name: '', mode: 'gateway', root: '', credentialRef: '' })
const operation = ref({ id: '', method: 'GET', path: '' })
const spec = ref('')
const preview = ref<unknown>()
const grant = ref({ operationId: '', workspaceId: '' })
const grantId = ref('')
const busy = ref(false)
const error = ref('')
const notice = ref('')
const report = ref<unknown>()

const editingService = computed(() => !!(spec.value || operation.value.id || operation.value.path || grant.value.operationId))
const changed = computed(() => editingService.value || !!(service.value.id || service.value.name ||
  service.value.root || service.value.credentialRef || grant.value.workspaceId || grantId.value))
watch(changed, value => emit('changed', value))
watch(busy, value => emit('busy', value))
function choose(select: HTMLSelectElement) {
  if (editingService.value && !confirm('切換服務將清除未送出的操作、授權選項與規格，繼續？')) {
    select.value = serviceId.value
    return
  }
  serviceId.value = select.value
}
watch([serviceId, spec], () => { preview.value = undefined })
watch(serviceId, () => {
  spec.value = ''
  operation.value = { id: '', method: 'GET', path: '' }
  grant.value.operationId = ''
})

async function run(action: () => Promise<void>) {
  busy.value = true
  error.value = notice.value = ''
  report.value = undefined
  try { await action() }
  catch (e) { error.value = String(e) }
  finally { busy.value = false }
}
async function load(id = serviceId.value) {
  services.value = (await request<Service[]>(props.base + '/services')).data
  serviceId.value = services.value.find(s => s.id === id)?.id ?? services.value[0]?.id ?? ''
}
async function register() {
  const { id, name, mode, root, credentialRef } = service.value
  if (mode === 'direct') {
    const url = new URL(root)
    if (!/^https?:$/.test(url.protocol) || url.username || url.password || /[?#]/.test(root))
      throw new Error('請使用平台核准的 HTTP(S) 根網址，不可包含帳密、查詢字串或片段。')
  }
  await request(props.base + '/services', { id, name, mode, root: mode === 'direct' ? root : undefined,
    credentialRef: credentialRef || undefined })
  notice.value = '已登錄服務 ' + name
  service.value = { id: '', name: '', mode: 'gateway', root: '', credentialRef: '' }
  await load(editingService.value ? serviceId.value : id)
}
async function add() {
  const path = operation.value.path
  if (!/^(?:\/(?:[A-Za-z0-9_-]+|\{id\}))+$/.test(path) || path.split('{id}').length > 2)
    throw new Error('路徑須以 / 分段，限英數字、底線、連字號及至多一個 {id}，不可包含查詢字串。')
  await request(endpoint.value + '/operations', operation.value)
  notice.value = '已新增操作 ' + operation.value.id
  operation.value = { id: '', method: 'GET', path: '' }
  preview.value = undefined
  await load()
}
async function importSpec(apply: boolean) {
  if (apply && !preview.value) return
  let document: unknown
  try { document = JSON.parse(spec.value) }
  catch { throw new Error('規格 JSON 格式錯誤，請檢查後重試。') }
  if (!document || typeof document !== 'object' || Array.isArray(document)) throw new Error('請提供 OpenAPI JSON 物件。')
  preview.value = undefined
  const { data } = await request(endpoint.value + '/imports', { spec: document, apply })
  if (!apply) {
    preview.value = data
    return
  }
  spec.value = ''
  report.value = data
  notice.value = '已套用匯入結果。'
  await load()
}
async function share() {
  const { data } = await request<{ grantId?: string; id?: string }>(props.base + '/grants', grant.value)
  grantId.value = data?.grantId ?? data?.id ?? ''
  notice.value = '已送出操作授權，請保存授權 ID 以供撤銷。'
  report.value = data
}
async function revoke() {
  if (!confirm('確認撤銷授權 ' + grantId.value + '？可能影響使用此操作的流程。')) return
  report.value = (await request(props.base + '/grants/' + encodeURIComponent(grantId.value), undefined, {}, 'DELETE')).data
  notice.value = '已送出撤權。請確認受影響版本與節點狀態，既有流量可能仍在執行。'
  grantId.value = ''
  await load()
}
onMounted(() => run(async () => {
  await load()
  if (props.admin) {
    try { profiles.value = (await request<Profile[]>(props.base + '/credential-profiles')).data }
    catch (e) { profileError.value = String(e) }
  }
}))
</script>

<template>
  <fieldset class="card stack" :disabled="busy">
    <h2>服務目錄</h2>
    <p v-if="busy" role="status">處理中…</p>
    <p v-if="error" role="alert" class="warning">{{ error }}</p>
    <div v-if="notice" class="notice" role="status">
      {{ notice }}
      <pre v-if="report">{{ JSON.stringify(report, null, 2) }}</pre>
    </div>
    <details v-if="admin">
      <summary>登錄服務</summary>
      <form class="stack" @submit.prevent="run(register)">
        <div class="row">
          <label class="grow">服務 ID<input v-model.trim="service.id" required /></label>
          <label class="grow">服務名稱<input v-model.trim="service.name" required /></label>
          <label>連線模式<select v-model="service.mode"><option value="gateway">Gateway</option><option value="direct">Direct</option></select></label>
        </div>
        <p v-if="service.mode === 'direct'" class="warning">直接連線不會自動套用目標路由的外掛。</p>
        <label v-if="service.mode === 'direct'">平台核准的根網址<input v-model.trim="service.root" type="url" required /></label>
        <p v-if="profileError" class="warning">認證設定檔載入失敗 · {{ profileError }}</p>
        <label>認證設定檔
          <select v-model="service.credentialRef">
            <option value="">未指定</option>
            <option v-for="p in profiles" :key="p.id" :value="p.id">{{ p.name }} · {{ p.type }} · {{ p.id }}</option>
          </select>
        </label>
        <button :disabled="!service.id || !service.name">新增服務</button>
      </form>
    </details>
    <label v-if="services.length">選擇服務
      <select :value="serviceId" @change="choose($event.target as HTMLSelectElement)">
        <option v-for="s in services" :key="s.id" :value="s.id">{{ s.name }} · {{ s.id }}</option>
      </select>
    </label>
    <p v-else-if="!busy">目前沒有可見的服務。</p>
    <template v-if="current">
      <p v-if="!current.operations.length">尚無可用操作。</p>
      <div v-for="op in current.operations" :key="op.id" class="row">
        <span class="badge">{{ op.method }}</span><code class="grow">{{ op.path }}</code>
        <span>{{ op.id }} · {{ op.mode || 'gateway' }} · {{ op.credentialRef || '未指定認證' }}</span>
      </div>
      <template v-if="admin">
        <form class="row" @submit.prevent="run(add)">
          <label class="grow">操作 ID<input v-model.trim="operation.id" required /></label>
          <label class="grow">GET 路徑<input v-model.trim="operation.path" placeholder="/orders/{id}" required /></label>
          <button :disabled="!operation.id || !operation.path">新增操作</button>
        </form>
        <details>
          <summary>匯入 OpenAPI 3.x</summary>
          <div class="stack">
            <label>規格 JSON（請先移除機密）<textarea v-model="spec" rows="8" /></label>
            <p>匯入僅更新操作定義，規格內的伺服器不會取得目的地授權。</p>
            <button :disabled="!spec.trim()" @click="run(() => importSpec(false))">預覽匯入差異</button>
            <template v-if="preview">
              <pre>{{ JSON.stringify(preview, null, 2) }}</pre>
              <button class="primary" @click="run(() => importSpec(true))">確認套用匯入</button>
            </template>
          </div>
        </details>
        <form v-if="current.operations.length" class="row" @submit.prevent="run(share)">
          <label class="grow">共享操作<select v-model="grant.operationId" required>
            <option disabled value="">選擇操作</option>
            <option v-for="op in current.operations" :key="op.id" :value="op.id">{{ op.id }} · {{ op.method }} {{ op.path }}</option>
          </select></label>
          <label class="grow">目標工作區 ID<input v-model.trim="grant.workspaceId" required /></label>
          <button :disabled="!grant.operationId || !grant.workspaceId">建立授權</button>
        </form>
      </template>
    </template>
    <form v-if="admin" class="row" @submit.prevent="run(revoke)">
      <label class="grow">授權 ID<input v-model.trim="grantId" required /></label>
      <button :disabled="!grantId">撤銷授權</button>
    </form>
  </fieldset>
</template>
