<script setup lang="ts">
import { computed, shallowRef, useTemplateRef } from 'vue'
import Editor from '../prototype/Editor.vue'
import sample from '../prototype/example.yaml?raw'

const project = shallowRef('default')
const requested = shallowRef(project.value)
const editor = useTemplateRef('editor')
const directory = new URL('.', document.baseURI).pathname
const host = computed(() => ({
  id: 'local', name: project.value, writable: true, source: sample, directory,
}))

function switchProject() {
  if (!requested.value || requested.value === project.value || !editor.value?.canLeave()) return
  project.value = requested.value
}
</script>

<template>
  <main class="bx">
    <header>
      <strong class="brand">Boxer · 離線</strong>
      <b>目前專案 {{ project }}</b>
      <input v-model.trim="requested" maxlength="64" aria-label="專案名稱" @keydown.enter="switchProject">
      <button :disabled="!requested || requested === project" @click="switchProject">開啟或建立</button>
      <small>同名專案會還原本機流程。匯入流程或切換專案會重設環境與測資，請先匯出。僅使用合成資料。</small>
    </header>
    <Editor ref="editor" :key="project" :host="host"/>
  </main>
</template>
