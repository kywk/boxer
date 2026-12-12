<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { ApiError, request, type Draft } from './api'
import { sample } from './simulation'
import { compare, maskedJSON, maskedText, validExpected, type CaseSummary, type Fixture, type TestResult } from './testCases'

const props = defineProps<{ path: string; draft: Draft; dirty: boolean; disabled: boolean }>()
const emit = defineEmits<{ busy: [boolean]; changed: [boolean] }>()
const url = props.path + '/test-cases'
const open = ref(false)
const busy = ref(false)
const cases = shallowRef<CaseSummary[]>([])
const id = ref('')
const name = ref('')
const content = ref('')
const saved = ref('')
const snapshot = computed(() => JSON.stringify([name.value, content.value]))
const changed = computed(() => !!saved.value && snapshot.value !== saved.value)
const error = ref('')
const result = shallowRef<TestResult>()
const verdict = ref('')
const index = ref(0)
const event = computed(() => result.value?.trace[index.value])
const item = (key: string) => url + '/' + encodeURIComponent(key)

watch(changed, value => emit('changed', value))
watch([snapshot, () => props.dirty, () => props.draft.draftVersion], () => {
  result.value = undefined
  error.value = ''
})

async function run(action: () => Promise<void>) {
  busy.value = true
  emit('busy', true)
  result.value = undefined
  error.value = ''
  try { await action() }
  catch (e) {
    if (e instanceof ApiError) {
      const detail = e.status === 409 ? '草稿版本已變更，請重新載入流程。'
        : e.status === 422 ? '資料不完整或不支援此操作，請檢查案例與流程。'
        : e.status === 403 ? '缺少測試權限。' : '案例 API 請求失敗。'
      error.value = [e.status, detail, e.path].join(' ')
    } else error.value = '無法處理案例，請確認服務與資料格式。'
  } finally {
    busy.value = false
    emit('busy', false)
  }
}

function load(data: CaseSummary & Fixture) {
  const { caseId, name: title, ...fixture } = data
  id.value = caseId
  name.value = maskedText(title)
  content.value = maskedJSON(fixture)
  saved.value = snapshot.value
}

function reset() {
  const mocks = Object.fromEntries(props.draft.steps.map(step => {
    const body = sample(step.operationRef, 'C001')
    return [step.id, [{ status: 200, body: body ? JSON.parse(body) : {} }]]
  }))
  load({ caseId: '', name: '', input: { id: 'C001' }, mocks })
}

function toggle() {
  open.value = !open.value
  if (!open.value) return
  if (!saved.value) reset()
  run(async () => { cases.value = (await request<CaseSummary[]>(url)).data })
}

function choose(select: HTMLSelectElement) {
  const next = select.value
  select.value = id.value
  if (changed.value && !confirm('放棄未儲存的案例變更？')) return
  run(async () => {
    if (!next) return reset()
    load((await request<CaseSummary & Fixture>(item(next))).data)
  })
}

async function save() {
  let fixture
  try { fixture = JSON.parse(content.value) }
  catch { error.value = '案例 JSON 格式錯誤。'; return }
  if (!fixture?.input || !fixture.mocks ||
    Object.keys(fixture).some(k => !['input', 'mocks', 'expected'].includes(k)) ||
    !validExpected(fixture.expected)) {
    error.value = '請提供 input、mocks。選填的 expected 僅支援 status、headers、body、calls。'
    return
  }
  const body = { name: name.value, ...fixture }
  if (maskedJSON(body).includes('••••')) {
    error.value = '請移除認證、機密欄位及遮罩值，再儲存案例。'
    return
  }
  const { data } = await request<CaseSummary & Fixture>(id.value ? item(id.value) : url, body, {}, id.value ? 'PUT' : undefined)
  cases.value = [...cases.value.filter(c => c.caseId !== data.caseId), { caseId: data.caseId, name: data.name }]
  load(data)
}

async function remove() {
  if (!confirm('確定要永久刪除這筆測試案例？')) return
  await request(item(id.value), undefined, {}, 'DELETE')
  cases.value = cases.value.filter(c => c.caseId !== id.value)
  reset()
}

async function execute() {
  const { expected } = JSON.parse(content.value) as Fixture
  if (!validExpected(expected) || snapshot.value.includes('••••')) {
    error.value = '案例含遮罩值或不支援的預期欄位，請修正後儲存。'
    return
  }
  const { data } = await request<TestResult>(props.path + '/tests', {
    draftVersion: props.draft.draftVersion, caseId: id.value, mode: 'mock',
  })
  verdict.value = compare(expected, data)
  index.value = 0
  result.value = data
}
</script>

<template>
  <section class="stack">
    <button :aria-expanded="open" :disabled="disabled" @click="toggle">測試案例{{ changed ? ' · 未儲存' : '' }}</button>
    <fieldset v-if="open" class="stack" :disabled="disabled || busy">
      <p>案例由工作區成員共用，限去識別化合成資料。僅執行模擬，不連線至目標服務。</p>
      <select aria-label="選擇測試案例" :value="id" @change="choose($event.target as HTMLSelectElement)">
        <option value="">＋ 新增案例</option>
        <option v-for="c in cases" :key="c.caseId" :value="c.caseId">{{ maskedText(c.name) }}</option>
      </select>
      <label>案例名稱<input v-model.trim="name" maxlength="200" /></label>
      <label>案例 JSON<textarea v-model="content" rows="10" spellcheck="false" /></label>
      <p>mocks 依節點 ID 逐次取用，每筆必填 status，可加 body、delayMs。選填 expected 可比對 status、headers、body 與 calls。</p>
      <div class="row">
        <button :disabled="!name || !changed" @click="run(save)">{{ id ? '更新案例' : '建立案例' }}</button>
        <button v-if="id" @click="run(remove)">刪除案例</button>
        <button class="primary" :disabled="!id || changed || dirty" @click="run(execute)">執行案例</button>
      </div>
      <p v-if="dirty || changed">請先儲存草稿與案例後再執行。</p>
      <p v-if="busy" role="status">處理中…</p>
      <p v-if="error" class="warning" role="alert">{{ error }}</p>
      <template v-if="result">
        <strong>Go 模擬 · {{ name }} · 草稿 #{{ draft.draftVersion }}</strong>
        <p role="status" :class="verdict.startsWith('第一') ? 'warning' : 'notice'">{{ verdict }}</p>
        <strong>HTTP {{ result.status }} · {{ result.calls }} 次呼叫 · {{ result.elapsedMs }} ms</strong>
        <pre>{{ maskedJSON({ headers: result.headers, body: result.body }) }}</pre>
        <template v-if="event">
          <h2>軌跡回放 · {{ index + 1 }} / {{ result.trace.length }}</h2>
          <div class="row">
            <button :disabled="index === 0" @click="index--">上一步</button>
            <select v-model="index" class="grow" aria-label="回放步驟">
              <option v-for="(entry, i) in result.trace" :key="i" :value="i">{{ i + 1 }} · {{ entry.nodeId }}</option>
            </select>
            <button :disabled="index + 1 === result.trace.length" @click="index++">下一步</button>
          </div>
          <p aria-live="polite">{{ event.nodeId }} · 第 {{ event.attempt }} 次嘗試 · HTTP {{ event.status }} · {{ event.elapsedMs }} ms</p>
        </template>
      </template>
    </fieldset>
  </section>
</template>

<style scoped>
fieldset { min-width: 0; padding: 0; border: 0; margin: 0; }
</style>
