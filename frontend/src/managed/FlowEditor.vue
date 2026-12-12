<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import type { Draft } from './api'
import { b01, structure, type Block } from './instructions'
import ProgramBlock from './ProgramBlock.vue'

const draft = defineModel<Draft>({ required: true })
const editing = defineModel<boolean>('editing', { required: true })
defineProps<{ disabled: boolean; editable: boolean }>()
const raw = shallowRef('')
const error = shallowRef('')
const steps = computed(() => draft.value.steps.map(s => s.id))
const content = computed(() => ({ program: draft.value.program, onError: draft.value.onError }))
const valid = computed(() => structure.safeParse(content.value).success)
// 通過結構檢查後直接編輯草稿，保留欄位順序和未儲存的輸入。
const main = computed({
  get: () => draft.value.program as Block | undefined,
  set: value => { draft.value.program = value },
})
const handler = computed({
  get: () => draft.value.onError as Block | undefined,
  set: value => { draft.value.onError = value },
})
function loadExample() {
  if ((main.value || Object.hasOwn(draft.value.response.body, 'total')) &&
    !confirm('以 B01 取代主流程及 total 回應對應？其他操作與錯誤處理將保留。')) return
  main.value = b01()
  draft.value.response.body.total = '$total'
}
function edit() {
  raw.value = JSON.stringify(content.value, null, 2)
  error.value = ''
  editing.value = true
}
function apply() {
  try {
    const parsed = structure.safeParse(JSON.parse(raw.value))
    if (!parsed.success) {
      const first = parsed.error.issues[0]!
      error.value = (first.path.join('.') || '根物件') + ' 結構錯誤或包含未支援的指令與欄位。'
      return
    }
    main.value = parsed.data.program
    handler.value = parsed.data.onError
    editing.value = false
  } catch { error.value = 'JSON 格式錯誤，請檢查括號、逗號與雙引號。' }
}
</script>

<template>
  <div class="flow-editor">
    <fieldset class="stack" :disabled="disabled || !editable">
      <div class="row">
        <h2 class="grow">流程控制</h2>
        <button v-if="!editing && editable" @click="edit">編輯 JSON</button>
      </div>
      <template v-if="editing">
        <p>根物件只接受 program 與 onError。省略 program 會恢復操作表順序，省略 onError 會移除全域錯誤處理。</p>
        <textarea v-model="raw" rows="20" aria-label="流程 JSON" spellcheck="false" />
        <p v-if="error" class="warning" role="alert">{{ error }}</p>
        <div class="row">
          <button class="primary" @click="apply">套用至草稿</button>
          <button @click="editing = false">取消編輯</button>
        </div>
      </template>
      <template v-else>
        <p class="notice">輸入為入口 id。使用 $customer.id、$count($policies.items)、$customer.id = "C001" 或 JSON 常值。僅支援這些 JSONata 語法，輸出名稱不含 $。</p>
        <div class="row" v-if="editable">
          <button v-if="!main" @click="main = steps.map(step => ({ op: 'call', step }))">依操作表建立流程</button>
          <button v-else @click="main = undefined">移除主流程並恢復串行</button>
          <button v-if="steps.includes('customer') && steps.includes('policies')" @click="loadExample">套用 B01 平行範例</button>
        </div>
        <p v-if="!valid" class="warning">無法顯示此結構，請在 JSON 編輯器修正。</p>
        <template v-else>
          <h2>主流程</h2>
          <ProgramBlock v-if="main" v-model="main" :steps="steps" :depth="1" />
          <p v-else>依操作表串行呼叫 {{ steps.join(' → ') }}</p>
          <div class="row">
            <h2 class="grow">全域錯誤處理</h2>
            <button v-if="handler" @click="handler = undefined">移除處理器</button>
            <button v-else @click="handler = []">＋ 新增處理器</button>
          </div>
          <template v-if="handler">
            <p>未處理的失敗只進入一次，須提供完整回應來源。</p>
            <ProgramBlock v-model="handler" :steps="steps" :depth="1" />
          </template>
        </template>
        <details><summary>檢視流程 JSON</summary><pre>{{ JSON.stringify(content, null, 2) }}</pre></details>
      </template>
    </fieldset>
  </div>
</template>

<style scoped>
.flow-editor { min-width: 0; overflow: auto; padding: 20px; background: #edf3f7; }
.flow-editor fieldset { min-width: 0; border: 0; max-width: 900px; margin: auto; }
@media (max-width: 760px) { .flow-editor { max-height: 65dvh; padding: 10px; } }
</style>
