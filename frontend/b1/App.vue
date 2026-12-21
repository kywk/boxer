<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import { hosts } from './manager/hosts'
import { drafts } from './manager/drafts'
import Editor from './prototype/Editor.vue'
import Gallery from './prototype/Gallery.vue'
import Manager from './manager/Manager.vue'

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
  catch { preview.value = '無法讀取本機草稿' }
}
</script>

<template>
  <main class="bx" :class="{ 'kong-editor': inManager }" :data-theme="inManager ? 'light' : theme === 'auto' ? host.theme ?? (dark ? 'dark' : 'light') : theme">
    <Manager v-if="inManager" />
    <template v-else>
    <header>
      <strong class="brand">◈ Boxer</strong>
      <select :value="host.id" aria-label="開啟來源" @change="switchHost">
        <option v-for="item in hosts" :key="item.id" :value="item.id">{{ item.name }}</option>
      </select>
      <small>{{ managed ? 'Kong Manager 模擬' : '獨立模式' }}</small>
      <span class="fill"></span>
      <button v-if="managed && !gallery && mode !== 'preview'" @click="back">← 返回實例</button>
      <button v-if="managed && !gallery && mode !== 'preview'" @click="mode = mode === 'full' ? 'embed' : 'full'">
        {{ mode === 'full' ? '內嵌' : '展開全螢幕' }}
      </button>
      <button @click="gallery = !gallery">{{ gallery ? '返回工作台' : '元件展示' }}</button>
      <select v-model="theme" aria-label="主題">
        <option value="auto">跟隨系統</option><option value="light">淺色</option><option value="dark">深色</option>
      </select>
    </header>
    <Gallery v-if="gallery" />
    <div v-show="!gallery" :class="{ embed: managed && mode === 'embed' }">
      <div v-if="managed && mode !== 'full'" class="crumb">Kong Manager　 /　 Plugins　 /　 boxer　 /　 {{ host.id }}</div>
      <section v-if="managed && mode === 'preview'" class="preview">
        <h1>{{ host.name }}</h1>
        <p>模擬線上 v1 · {{ host.id }} · {{ host.writable ? '可編輯本機草稿' : '唯讀' }}</p>
        <template v-if="host.source">
          <button class="primary" @click="mode = 'embed'">內嵌編輯器</button>
          <button @click="mode = 'full'">全螢幕開啟</button>
          <h3>本機草稿與模擬線上來源</h3>
          <p>{{ preview === host.source ? '內容相同' : '草稿已有變更，線上版本未變更' }}</p>
          <div class="compare"><pre>{{ preview }}</pre><pre>{{ host.source }}</pre></div>
        </template>
        <p v-else class="bad">只有 plan 與 plan_hash，缺少 YAML 來源。請先還原並核對，禁止覆寫。</p>
      </section>
      <Editor ref="editor" v-else-if="host.source" :key="host.id" :host="host" />
    </div>
    </template>
  </main>
</template>
