<script setup lang="ts">
import { computed, shallowRef, useTemplateRef } from 'vue'
import Editor from '../prototype/Editor.vue'
import sample from '../prototype/example.yaml?raw'
import LocaleSelect from '../i18n/LocaleSelect.vue'
import { t } from '../i18n'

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
      <strong class="brand">{{ t('offline.brand') }}</strong>
      <b>{{ t('offline.current',{project}) }}</b>
      <input v-model.trim="requested" maxlength="64" :aria-label="t('offline.projectName')" @keydown.enter="switchProject">
      <button :disabled="!requested || requested === project" @click="switchProject">{{ t('offline.open') }}</button>
      <small>{{ t('offline.notice') }}</small>
      <LocaleSelect />
    </header>
    <Editor ref="editor" :key="project" :host="host"/>
  </main>
</template>
