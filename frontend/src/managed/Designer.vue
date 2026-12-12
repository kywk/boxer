<script setup lang="ts">
import { computed, ref, shallowRef, onUnmounted } from 'vue'
import { request, type Draft, type Flow, type Service } from './api'
import { simulate } from './simulation'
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
const operations = computed(() => props.services.flatMap(s => s.operations))
const service = computed(() => props.services.find(s => s.operations.some(o => o.id === step.value?.operationRef)))
const sources = computed(() => draft.value.steps.flatMap(s => {
  const root = '$' + s.id
  return s.operationRef === 'policies' ? [root, root + '.items'] : [root, root + '.id', root + '.name']
}))
const saving = shallowRef(false)
const locked = shallowRef(false)
const error = shallowRef('')
const customer = shallowRef('C001')
const result = shallowRef('')
const tested = shallowRef('')
const field = shallowRef('')

function defaults() {
  draft.value.steps = ['customer', 'policies'].map(id => ({ id, operationRef: id }))
  draft.value.response = { status: 200, headers: { 'X-Boxer-Test': 'overview' },
    body: { customer: '$customer', policies: '$policies.items' } }
  selection.value = 1
}
if (props.canEdit && !draft.value.steps?.length) defaults()

function chooseService(event: Event) {
  const id = (event.target as HTMLSelectElement).value
  const operation = props.services.find(s => s.id === id)?.operations[0]
  if (operation && step.value) step.value.operationRef = operation.id
}
function addField() {
  if (!field.value || Object.hasOwn(draft.value.response.body, field.value)) return
  draft.value.response.body = { ...draft.value.response.body, [field.value]: sources.value[0] ?? '' }
  field.value = ''
}
function test() {
  tested.value = JSON.stringify([draft.value, customer.value])
  try { result.value = JSON.stringify(simulate(draft.value, operations.value, customer.value), null, 2) }
  catch (e) { result.value = String(e) }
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
      <button :disabled="saving || locked" @click="close">← 端點</button>
      <div class="grow"><h2>{{ draft.name }}</h2><code>{{ flow.flowId }}</code></div>
      <span>{{ active ? '線上 v' + active : '尚未發布' }}</span>
      <span class="badge">草稿 #{{ draft.draftVersion }} · {{ dirty ? '未儲存' : '已儲存' }}</span>
      <button v-if="canEdit" class="primary" :disabled="saving || locked || !tag || !dirty" @click="save">
        {{ saving ? '儲存中…' : '儲存草稿' }}
      </button>
    </div>
    <div v-if="error || !tag" role="alert" class="warning">{{ error || '缺少 ETag，無法儲存。' }}
      <details><summary>檢視本機草稿</summary><pre>{{ JSON.stringify(draft, null, 2) }}</pre></details>
    </div>
    <div class="workbench">
      <Pipeline :draft="draft" :operations="operations" :editable="canEdit" v-model="selection" />
      <aside>
        <fieldset class="stack" :disabled="!canEdit || saving || locked">
          <p class="eyebrow">STEP 0{{ selection + 1 }} / 串行流程</p>
          <template v-if="selection === 0">
            <h2>請求入口</h2>
            <label>端點名稱<input v-model.trim="draft.name" /></label>
            <label>主機<input v-model.trim="draft.trigger.host" /></label>
            <label>GET 路徑<input v-model.trim="draft.trigger.path" /></label>
          </template>
          <template v-else-if="step">
            <h2>HTTP 呼叫 · {{ step.id }}</h2>
            <label>後端服務
              <select :value="service?.id ?? ''" @change="chooseService">
                <option disabled value="">請選擇服務</option>
                <option v-for="s in services" :key="s.id" :value="s.id" :disabled="!s.operations.length">{{ s.name }}</option>
              </select>
            </label>
            <label>核准操作
              <select v-model="step.operationRef">
                <option v-for="op in service?.operations" :key="op.id" :value="op.id">{{ op.method }} {{ op.path }}</option>
              </select>
            </label>
            <button @click="draft.steps.reverse(); selection = 3 - selection">⇅ 交換呼叫順序</button>
            <button @click="selection = draft.steps.length + 1">設定回應對應 →</button>
          </template>
          <template v-else>
            <h2>回應對應 · {{ draft.response.status }}</h2>
            <label>X-Boxer-Test<input v-model="draft.response.headers['X-Boxer-Test']" /></label>
            <div v-for="(_, key) in draft.response.body" :key="key" class="row">
              <label class="grow">{{ key }}
                <select v-model="draft.response.body[key]">
                  <option v-for="src in sources" :key="src">{{ src }}</option>
                </select>
              </label>
              <button :aria-label="'移除 ' + key" @click="delete draft.response.body[key]">移除</button>
            </div>
            <form class="row" @submit.prevent="addField">
              <input v-model.trim="field" class="grow" placeholder="新欄位名稱" aria-label="新欄位名稱" />
              <button :disabled="!field || Object.hasOwn(draft.response.body, field)">新增欄位</button>
            </form>
          </template>
          <button v-if="draft.steps.length !== 2" @click="defaults">套用 B01 雙節點範例</button>
        </fieldset>
        <section v-if="canEdit" class="stack">
          <h2>本機模擬</h2>
          <div class="row"><input v-model.trim="customer" aria-label="客戶 ID" class="grow" /><button @click="test">執行模擬</button></div>
          <p>僅使用 B01 合成資料，不呼叫後端服務。</p>
          <template v-if="result">
            <strong>{{ tested === JSON.stringify([draft, customer]) ? '模擬結果' : '先前結果' }}</strong>
            <pre>{{ result }}</pre>
          </template>
        </section>
        <Release :base="base" :path="path" :draft="draft" :active="active" :dirty="dirty || saving"
          :can-edit="canEdit" :can-publish="canPublish" @activated="active = $event" @lock="locked = $event" />
      </aside>
    </div>
  </div>
</template>
