<script setup lang="ts">
import { shallowRef } from 'vue'
import { compile, display, InvalidInput } from './expressions'

const props = defineProps<{ label: string; jsonOnly?: boolean; optional?: boolean }>()
const value = defineModel<unknown>()
const typing = shallowRef<string>()
function update(event: Event) {
  const text = (event.target as HTMLInputElement).value
  typing.value = text
  value.value = props.optional && !text.trim() ? undefined : compile(text, props.jsonOnly)
}
</script>

<template>
  <label>{{ label }}
    <input :value="typing ?? display(value, jsonOnly)" :list="jsonOnly ? undefined : 'managed-sources'"
      :placeholder="jsonOnly ? '未填時使用 null' : optional ? '沿用入口 id' : '$customer.id'"
      :aria-invalid="value instanceof InvalidInput"
      @input="update" @blur="typing = undefined" />
    <span v-if="value instanceof InvalidInput" class="warning">{{ jsonOnly ? '請輸入合法 JSON' : '無法編譯，請使用參照、JSON 常值、$count 或等號比較。' }}</span>
  </label>
</template>
