<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import { hosts } from './manager/hosts'
import { drafts } from './manager/drafts'
import Editor from './prototype/Editor.vue'
import Gallery from './prototype/Gallery.vue'
import Manager from './manager/Manager.vue'
import LocaleSelect from './i18n/LocaleSelect.vue'
import { t } from './i18n'

const inManager = window !== parent || new URL(location.href).searchParams.has('instanceId')
const host = shallowRef(hosts[0]!)
const mode = shallowRef('full')
const theme = shallowRef('auto')
const system = window.matchMedia("(prefers-color-scheme: dark)")
const dark = shallowRef(system.matches)
system.onchange = event => { dark.value = event.matches }
const gallery = shallowRef(false)
const managed = computed(() => host.value.id !== 'local')
const preview = shallowRef('')
const editor = shallowRef<InstanceType<typeof Editor> | null>(null)
function switchHost(event: Event) {
  const select = event.target as HTMLSelectElement
  if (editor.value && !editor.value.canLeave()) {
    select.value = host.value.id
    return
  }
  host.value = hosts[select.selectedIndex]!
  gallery.value = false
  back()
}
function back() {
  mode.value = 'preview'
  if (!managed.value) return
  try { preview.value = drafts(host.value).read() ?? '' }
  catch { preview.value = t('app.draftReadFailed') }
}
</script>

<template>
  <main class="bx" :class="{ 'kong-editor': inManager }" :data-theme="inManager ? 'light' : theme === 'auto' ? host.theme ?? (dark ? 'dark' : 'light') : theme">
    <Manager v-if="inManager" />
    <template v-else>
    <header>
      <strong class="brand">◈ Boxer</strong>
      <select :value="host.id" :aria-label="t('app.source')" @change="switchHost">
        <option v-for="item in hosts" :key="item.id" :value="item.id">{{ item.name }}</option>
      </select>
      <small>{{ managed ? t('app.managerSim') : t('app.standalone') }}</small>
      <span class="fill"></span>
      <button v-if="managed && !gallery && mode !== 'preview'" @click="back">{{ t('app.backToInstance') }}</button>
      <button v-if="managed && !gallery && mode !== 'preview'" @click="mode = mode === 'full' ? 'embed' : 'full'">
        {{ mode === 'full' ? t('app.embed') : t('app.fullscreen') }}
      </button>
      <button @click="gallery = !gallery">{{ gallery ? t('app.backToWorkbench') : t('app.gallery') }}</button>
      <select v-model="theme" :aria-label="t('app.theme')">
        <option value="auto">{{ t('app.themeAuto') }}</option><option value="light">{{ t('app.themeLight') }}</option><option value="dark">{{ t('app.themeDark') }}</option>
      </select>
      <LocaleSelect />
    </header>
    <Gallery v-if="gallery" />
    <div v-show="!gallery" :class="{ embed: managed && mode === 'embed' }">
      <div v-if="managed && mode !== 'full'" class="crumb">Kong Manager　 /　 Plugins　 /　 boxer　 /　 {{ host.id }}</div>
      <section v-if="managed && mode === 'preview'" class="preview">
        <h1>{{ host.name }}</h1>
        <p>{{ t('app.previewMeta',{id:host.id,access:host.writable ? t('app.writable') : t('common.readOnly')}) }}</p>
        <template v-if="host.source">
          <button class="primary" @click="mode = 'embed'">{{ t('app.openEmbedded') }}</button>
          <button @click="mode = 'full'">{{ t('app.openFullscreen') }}</button>
          <h3>{{ t('app.compareTitle') }}</h3>
          <p>{{ preview === host.source ? t('app.same') : t('app.changed') }}</p>
          <div class="compare"><pre>{{ preview }}</pre><pre>{{ host.source }}</pre></div>
        </template>
        <p v-else class="bad">{{ t('app.missingSource') }}</p>
      </section>
      <Editor ref="editor" v-else-if="host.source" :key="host.id" :host="host" />
    </div>
    </template>
  </main>
</template>
