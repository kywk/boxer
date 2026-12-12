<script setup lang="ts">
import { computed, ref, shallowRef, onUnmounted } from 'vue'
import { request, type Draft, type Flow, type Service } from './api'
import { fields, issue, sample, simulate, validId } from './simulation'
import Pipeline from './Pipeline.vue'
import Release from './Release.vue'

const props = defineProps<{
  base: string; flow: Flow; initial: Draft; etag: string; services: Service[]
  canEdit: boolean; canPublish: boolean
}>()
const emit = defineEmits<{ close: [] }>()
const path = props.base + '/flows/' + encodeURIComponent(props.flow.flowId)
const draft = ref<Draft>(JSON.parse(JSON.stringify(props.initial)))
const active = shallowRef(props.flow.activeRevision)
const saved = shallowRef(JSON.stringify(props.initial))
const tag = shallowRef(props.etag)
const dirty = computed(() => saved.value !== JSON.stringify(draft.value))
const selection = shallowRef(1)
const step = computed(() => draft.value.steps[selection.value - 1])
const services = shallowRef(props.services)
const operations = computed(() => services.value.flatMap(s => s.operations).filter(op => op.method === 'GET'))
const service = computed(() => services.value.find(s => s.operations.some(o => o.id === step.value?.operationRef)))
const operation = computed(() => operations.value.find(op => op.id === step.value?.operationRef))
const problem = computed(() => issue(draft.value, operations.value))
const overrides = ref(new Map<string, string>())
const mocks = computed(() => draft.value.steps.map(s => overrides.value.get(s.id) ?? sample(s.operationRef, customer.value)))
const sources = computed(() => draft.value.steps.flatMap((s, i) => fields('$' + s.id, mocks.value[i] ?? '')))
const testing = shallowRef(false)
const snapshot = computed(() => JSON.stringify([draft.value, customer.value, mocks.value]))
const saving = shallowRef(false)
const locked = shallowRef(false)
const error = shallowRef('')
const customer = shallowRef('C001')
const result = shallowRef('')
const tested = shallowRef('')
const field = shallowRef('')

if (!draft.value.steps?.length) {
  draft.value.steps = []
  selection.value = 0
}

function addStep() {
  const steps = draft.value.steps
  if (steps.length >= 30) return
  let n = steps.length + 1
  while (steps.some(s => s.id === 'step' + n)) n++
  steps.push({ id: 'step' + n, operationRef: operations.value[0]?.id ?? '' })
  selection.value = steps.length
}
function move(offset: number) {
  const index = selection.value - 1
  const steps = draft.value.steps
  const current = steps[index]
  if (!current || !steps[index + offset]) return
  steps.splice(index, 1)
  steps.splice(index + offset, 0, current)
  selection.value += offset
}
function rename(event: Event) {
  const input = event.target as HTMLInputElement
  const id = input.value.trim()
  const current = step.value
  if (!current || current.id === id) return
  if (!validId.test(id) || draft.value.steps.some(s => s.id === id)) {
    input.value = current.id
    error.value = '節點 ID 不得重複，限 1–64 個英數字或底線，開頭不可為數字。'
    return
  }
  error.value = ''
  const old = current.id
  const mock = overrides.value.get(old)
  if (mock !== undefined) overrides.value.set(id, mock)
  overrides.value.delete(old)
  current.id = id
  const body = draft.value.response.body
  for (const [key, value] of Object.entries(body)) {
    if (value.split('.')[0] === '$' + old) body[key] = '$' + id + value.slice(old.length + 1)
  }
}
function removeStep() {
  if (!step.value || draft.value.steps.length <= 1) return
  overrides.value.delete(step.value.id)
  draft.value.steps.splice(selection.value - 1, 1)
  selection.value = Math.min(selection.value, draft.value.steps.length)
}
function choose(event: Event, byService = false) {
  const id = (event.target as HTMLSelectElement).value
  const operationId = byService ? services.value.find(s => s.id === id)?.operations.find(o => o.method === 'GET')?.id : id
  if (operationId && step.value && step.value.operationRef !== operationId) {
    overrides.value.delete(step.value.id)
    step.value.operationRef = operationId
  }
}
function addField() {
  if (!field.value || Object.hasOwn(draft.value.response.body, field.value)) return
  draft.value.response.body = { ...draft.value.response.body, [field.value]: sources.value[0] ?? '' }
  field.value = ''
}
async function test() {
  testing.value = true
  tested.value = snapshot.value
  try {
    services.value = (await request<Service[]>(props.base + '/services')).data
    result.value = JSON.stringify(simulate(draft.value, operations.value, customer.value, mocks.value), null, 2)
  } catch (e) { result.value = String(e) }
  finally { testing.value = false }
}
async function save() {
  saving.value = true
  error.value = ''
  try {
    const response = await request<Draft>(path + '/draft', draft.value, { 'If-Match': tag.value })
    tag.value = response.etag ?? ''
    draft.value = response.data
    saved.value = JSON.stringify(response.data)
  } catch (e) { error.value = String(e) }
  finally { saving.value = false }
}
function close() {
  if (!dirty.value || confirm('放棄未儲存的變更並返回清單？')) emit('close')
}
function warn(event: BeforeUnloadEvent) {
  if (dirty.value) event.preventDefault()
}
window.addEventListener('beforeunload', warn)
onUnmounted(() => window.removeEventListener('beforeunload', warn))
</script>

<template>
  <div class="designer">
    <div class="tools row">
      <button :disabled="saving || locked || testing" @click="close">← 端點</button>
      <div class="grow"><h2>{{ draft.name }}</h2><code>{{ flow.flowId }}</code></div>
      <span>{{ active ? '線上 v' + active : '尚未發布' }}</span>
      <span class="badge">草稿 #{{ draft.draftVersion }} · {{ dirty ? '未儲存' : '已儲存' }}</span>
      <button v-if="canEdit" class="primary" :disabled="saving || locked || testing || !tag || !dirty || !!problem" @click="save">
        {{ saving ? '儲存中…' : '儲存草稿' }}
      </button>
    </div>
    <div v-if="error || !tag" role="alert" class="warning">{{ error || '缺少 ETag，無法儲存。' }}
      <details><summary>檢視本機草稿</summary><pre>{{ JSON.stringify(draft, null, 2) }}</pre></details>
    </div>
    <div class="workbench">
      <Pipeline :draft="draft" :operations="operations" :editable="canEdit" v-model="selection" />
      <aside>
        <section class="stack">
          <div class="row">
            <select v-model="selection" class="grow" aria-label="跳至節點" :disabled="saving || locked || testing">
              <option :value="0">請求入口</option>
              <option v-for="(s, i) in draft.steps" :key="i" :value="i + 1">{{ i + 1 }} · {{ s.id }}</option>
              <option :value="draft.steps.length + 1">回應對應</option>
            </select>
            <button v-if="canEdit" :disabled="saving || locked || testing || draft.steps.length >= 30" @click="addStep">＋ 新增節點</button>
          </div>
          <p v-if="problem" class="warning" role="alert">{{ problem }}</p>
        </section>
        <fieldset class="stack" :disabled="!canEdit || saving || locked || testing">
          <template v-if="selection === 0">
            <h2>請求入口</h2>
            <label>端點名稱<input v-model.trim="draft.name" /></label>
            <label>主機<input v-model.trim="draft.trigger.host" /></label>
            <label>GET 路徑<input v-model.trim="draft.trigger.path" /></label>
          </template>
          <template v-else-if="step">
            <h2>HTTP 呼叫 · {{ step.id }}</h2>
            <label>節點 ID<input :value="step.id" maxlength="64" @change="rename" /></label>
            <label>後端服務
              <select :value="service?.id ?? ''" @change="choose($event, true)">
                <option disabled value="">請選擇服務</option>
                <option v-for="s in services" :key="s.id" :value="s.id" :disabled="!s.operations.some(op => op.method === 'GET')">{{ s.name }}</option>
              </select>
            </label>
            <label>核准操作
              <select :value="step.operationRef" @change="choose($event)">
                <option v-for="op in service?.operations.filter(o => o.method === 'GET')" :key="op.id" :value="op.id">{{ op.method }} {{ op.path }}</option>
              </select>
            </label>
            <code v-if="operation">{{ operation.mode || 'gateway' }} · {{ operation.id }} · {{ operation.credentialRef || '未指定認證' }}</code>
            <p v-if="operation?.mode === 'direct'" class="warning">直接連線不會自動套用目標路由的外掛。</p>
            <div v-if="canEdit" class="row">
              <button :disabled="selection === 1" @click="move(-1)">↑ 上移</button>
              <button :disabled="selection === draft.steps.length" @click="move(1)">↓ 下移</button>
              <button :disabled="draft.steps.length <= 1" @click="removeStep">刪除節點</button>
            </div>
            <template v-if="canEdit">
              <label>模擬回應 JSON
                <textarea rows="4" :value="mocks[selection - 1]" @input="overrides.set(step.id, ($event.target as HTMLTextAreaElement).value)" />
              </label>
              <button v-if="overrides.has(step.id)" @click="overrides.delete(step.id)">重設模擬資料</button>
              <code>可用欄位 · {{ fields('$' + step.id, mocks[selection - 1] ?? '').join('、') }}</code>
            </template>
            <button @click="selection = draft.steps.length + 1">設定回應對應 →</button>
          </template>
          <template v-else>
            <h2>回應對應 · {{ draft.response.status }}</h2>
            <label>X-Boxer-Test<input v-model="draft.response.headers['X-Boxer-Test']" /></label>
            <div v-for="(_, key) in draft.response.body" :key="key" class="row">
              <div class="grow stack">
                <label>{{ key }}<input v-model.trim="draft.response.body[key]" placeholder="$step.field" /></label>
                <select v-model="draft.response.body[key]" :aria-label="'選擇來源 ' + key">
                  <option v-if="!sources.includes(draft.response.body[key] ?? '')" :value="draft.response.body[key]">自訂來源</option>
                  <option v-for="src in sources" :key="src">{{ src }}</option>
                </select>
              </div>
              <button :aria-label="'移除 ' + key" @click="delete draft.response.body[key]">移除</button>
            </div>
            <form class="row" @submit.prevent="addField">
              <input v-model.trim="field" class="grow" placeholder="新欄位名稱" aria-label="新欄位名稱" />
              <button :disabled="!field || Object.hasOwn(draft.response.body, field)">新增欄位</button>
            </form>
          </template>
        </fieldset>
        <section v-if="canEdit" class="stack">
          <h2>本機模擬</h2>
          <div class="row"><input :disabled="testing" v-model.trim="customer" aria-label="客戶 ID" class="grow" /><button :disabled="saving || locked || testing" @click="test">執行模擬</button></div>
          <p>重查操作授權後僅使用本機模擬資料，不呼叫後端服務。模擬資料不隨草稿儲存。</p>
          <template v-if="result">
            <strong>{{ tested === snapshot ? '模擬結果' : '先前結果' }}</strong>
            <pre>{{ result }}</pre>
          </template>
        </section>
        <Release :base="base" :path="path" :draft="draft" :active="active" :dirty="dirty || saving" :invalid="!!problem" :testing="testing"
          :can-edit="canEdit" :can-publish="canPublish" @activated="active = $event" @lock="locked = $event" />
      </aside>
    </div>
  </div>
</template>
