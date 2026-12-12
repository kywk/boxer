<script setup lang="ts">
import { shallowRef } from 'vue'
import { create, labels, type Block, type Kind } from './instructions'
import ValueInput from './ValueInput.vue'

const nodes = defineModel<Block>({ required: true })
defineProps<{ steps: string[]; depth: number }>()
const kind = shallowRef<Kind>('call')
function move(i: number, delta: number) {
  const [node] = nodes.value.splice(i, 1)
  if (node) nodes.value.splice(i + delta, 0, node)
}
function changeCase(cases: Record<string, Block>, old: string | undefined, input?: HTMLInputElement) {
  let key = input?.value.trim() ?? ''
  if (!input) {
    let i = 1
    while (Object.hasOwn(cases, 'case' + i)) i++
    key = 'case' + i
  }
  if (!key || Object.hasOwn(cases, key) || ['__proto__', 'prototype', 'constructor'].includes(key)) {
    if (input) { input.value = old ?? ''; input.setCustomValidity('請輸入唯一且安全的分支名稱'); input.reportValidity() }
    return
  }
  cases[key] = old === undefined ? [] : cases[old]!
  if (old !== undefined) delete cases[old]
}
</script>

<template>
  <div class="stack block">
    <article v-for="(node, i) in nodes" :key="i" class="stack instruction">
      <div class="row">
        <strong class="grow">{{ i + 1 }} · {{ labels[node.op] }}</strong>
        <button aria-label="指令上移" :disabled="!i" @click="move(i, -1)">↑</button>
        <button aria-label="指令下移" :disabled="i === nodes.length - 1" @click="move(i, 1)">↓</button>
        <button @click="nodes.splice(i, 1)">移除指令</button>
      </div>
      <template v-if="node.op === 'call'">
        <label>操作與輸出
          <select v-model="node.step">
            <option v-if="!steps.includes(node.step)" disabled :value="node.step">{{ node.step || '請選擇' }}</option>
            <option v-for="id in steps" :key="id">{{ id }}</option>
          </select>
        </label>
        <ValueInput label="路徑 id（選填）" :model-value="node.arg" optional
          @update:model-value="$event === undefined ? delete node.arg : node.arg = $event" />
        <button v-if="node.onError" @click="delete node.onError">移除節點錯誤分支</button>
        <button v-else-if="depth < 5" @click="node.onError = [{ op: 'set', id: node.step, value: null }]">＋ 節點錯誤分支</button>
        <template v-if="node.onError">
          <b>失敗時須產生 ${{ node.step }}</b>
          <ProgramBlock v-model="node.onError" :steps="steps" :depth="depth + 1" />
        </template>
      </template>
      <label v-if="'id' in node">輸出名稱<input v-model.trim="node.id" maxlength="64" /></label>
      <ValueInput v-if="'value' in node" v-model="node.value" :label="node.op === 'set' ? '來源或運算' : '比對值（字串）'" />
      <template v-if="node.op === 'if'">
        <ValueInput v-model="node.test" label="條件（布林值）" />
        <b>條件成立</b>
        <ProgramBlock v-model="node.then" :steps="steps" :depth="depth + 1" />
        <b>否則</b>
        <ProgramBlock v-model="node.else" :steps="steps" :depth="depth + 1" />
      </template>
      <template v-if="node.op === 'switch'">
        <template v-for="(_, key) in node.cases" :key="key">
          <div class="row">
            <label class="grow">符合字串<input :value="key" @input="($event.target as HTMLInputElement).setCustomValidity('')"
              @change="changeCase(node.cases, key, $event.target as HTMLInputElement)" /></label>
            <button @click="delete node.cases[key]">移除分支</button>
          </div>
          <ProgramBlock v-model="node.cases[key]!" :steps="steps" :depth="depth + 1" />
        </template>
        <button @click="changeCase(node.cases, undefined)">＋ 比對分支</button>
        <b>未命中</b>
        <ProgramBlock v-model="node.default" :steps="steps" :depth="depth + 1" />
      </template>
      <template v-if="node.op === 'fork'">
        <p>all · 等待全部完成，依分支順序合併輸出。</p>
        <template v-for="(_, j) in node.branches" :key="j">
          <div class="row"><b class="grow">平行分支 {{ j + 1 }}</b>
            <button :disabled="node.branches.length <= 2" @click="node.branches.splice(j, 1)">移除分支</button>
          </div>
          <ProgramBlock v-model="node.branches[j]!" :steps="steps" :depth="depth + 1" />
        </template>
        <button :disabled="node.branches.length >= 10" @click="node.branches.push([])">＋ 平行分支</button>
      </template>
      <template v-if="node.op === 'each'">
        <label>陣列來源<input v-model.trim="node.items" list="managed-sources" /></label>
        <label>並行數<select v-model="node.concurrency">
          <option :value="undefined">預設 1</option>
          <option v-for="n in 10" :key="n" :value="n">{{ n }}</option>
        </select></label>
        <b>每項可用 $item 與 $index，最多 20 項</b>
        <ProgramBlock v-model="node.do" :steps="steps" :depth="depth + 1" />
        <ValueInput v-model="node.yield" label="依原順序收集" />
      </template>
    </article>
    <div class="row">
      <select v-model="kind" class="grow" aria-label="指令類型">
        <option v-for="(label, op) in labels" :key="op" :value="op" :disabled="depth >= 5 && !['call', 'set'].includes(op)">{{ label }}</option>
      </select>
      <button :disabled="depth > 5" @click="nodes.push(create(kind, steps))">＋ 新增指令</button>
    </div>
  </div>
</template>

<style scoped>
.instruction { background: white; border: 1px solid var(--line); border-left: 3px solid var(--accent); padding: 14px; border-radius: 9px; }
.instruction .instruction { padding: 8px; }
.instruction .block { background: #eef5f7; padding: 8px; border-radius: 6px; }
.block .row { gap: 6px; }
.block b { color: var(--accent); }
.block .grow { flex-basis: 110px; }
</style>
