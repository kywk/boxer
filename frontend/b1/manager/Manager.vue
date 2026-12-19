<script setup lang="ts">
import { shallowRef, onUnmounted } from 'vue'
import { parse } from 'yaml'
import example from '../../../lab/b2/gateway/kong.yaml?raw'
import Editor from '../prototype/Editor.vue'
import { accepts, channel } from '../../manager-integration/protocol.js'
import { composition, changes } from './aggregate'
import type { Host } from './hosts'

const instanceId = new URL(location.href).searchParams.get('instanceId')
const snapshot = shallowRef()
const host = shallowRef<Host>()
const review = shallowRef<ReturnType<typeof changes>>()
const preview = shallowRef(false)
const busy = shallowRef(false)
const blocked = shallowRef(false)
const note = shallowRef('等待 Manager 核對實例')
const send = (type:string, extra = {}) => parent.postMessage({
  channel, instanceId, type, version:snapshot.value?.version, ...extra,
}, location.origin)

function receive(event:MessageEvent) {
  if (!accepts(event,parent,location.origin,instanceId)) return
  const data = event.data
  if (snapshot.value) {
    if (!busy.value || !['saved','failed','cancel'].includes(data.type)) return
    busy.value = false
    if (data.type === 'cancel') { note.value = '已取消，線上設定未變更'; return }
    if (data.type === 'failed') {
      blocked.value = true
      note.value = data.message
      return
    }
  } else if (data.type !== 'init') return
  snapshot.value = data
  preview.value = false
  host.value = undefined
  if (!data.route) { note.value = '舊版 plan 缺少來源，僅供檢視'; return }
  try {
    const source = composition(data,parse(example).routes[0])
    host.value = {
      id:[data.workspace,data.routeId,instanceId].join('/'), name:data.route.name, source,
      writable:true, session:{text:data.draft ?? source, update:text => send('draft',{text})},
    }
    note.value = data.type === 'saved' ? '已儲存並重讀核對' : '依線上設定重建，服務綁定保持不變'
  } catch { note.value = '無法完整核對來源，僅可匯出設定' }
}
function compare() {
  preview.value = true
  review.value = undefined
  try {
    review.value = changes(host.value!.source!,host.value!.session!.text)
    if (!blocked.value) note.value = review.value.diff.length ? '請核對下列變更' : '線上節點沒有差異'
  } catch { if (!blocked.value) note.value = '草稿超出支援範圍或格式有誤，請匯出 YAML' }
}
function save() {
  if (busy.value || blocked.value || !snapshot.value.writable || !review.value?.diff.length) return
  busy.value = true
  send('save',{nodes:review.value.nodes,text:host.value!.session!.text})
}
function download() {
  const a = document.createElement('a')
  a.download = instanceId + (host.value ? '.yaml' : '.json')
  a.href = URL.createObjectURL(new Blob([host.value?.session?.text ?? JSON.stringify(snapshot.value.config,null,2)]))
  a.click()
  setTimeout(()=>URL.revokeObjectURL(a.href),1000)
}
if (parent !== window && instanceId && location.origin !== 'null') {
  window.addEventListener('message',receive)
  send('ready')
  onUnmounted(()=>window.removeEventListener('message',receive))
} else note.value = '請從 Manager 的實例頁開啟'
</script>

<template>
  <header>
    <strong>Boxer · {{ snapshot?.workspace }} / {{ snapshot?.route?.name ?? instanceId }}</strong>
    <span role="status">{{ note }}</span>
    <button v-if="host && !preview" @click="compare">預覽差異</button>
    <button v-if="preview" :disabled="busy" @click="preview=false">繼續編輯</button>
    <button v-if="snapshot" @click="download">匯出{{ host ? ' YAML' : '設定' }}</button>
    <button v-if="snapshot" :disabled="busy" @click="send('close')">返回原實例</button>
  </header>
  <section v-if="host && preview" class="preview">
    <p>{{ host.id }}</p>
    <p>服務綁定不變，註解與版面只留在本頁草稿。B2 固定圖可能拒絕節點修改。</p>
    <pre>{{ JSON.stringify(snapshot.config.services,null,2) }}</pre>
    <div v-if="!review" class="compare"><pre>{{ host.source }}</pre><pre>{{ host.session?.text }}</pre></div>
    <article v-for="row in review?.diff" :key="row.field">
      <h3>{{ row.field }}</h3>
      <div class="compare"><pre>線上版本{{ '\n' + row.before }}</pre><pre>草稿{{ '\n' + row.after }}</pre></div>
    </article>
    <button v-if="snapshot.writable && !blocked && review?.diff.length" class="primary"
      :disabled="busy" @click="save">{{ busy ? '核對中…' : '儲存至此實例…' }}</button>
    <p v-if="!snapshot.writable">API 未授權條件寫入，請匯出草稿。</p>
  </section>
  <div v-if="host" v-show="!preview">
    <Editor :key="snapshot.version" :host="host" />
  </div>
  <pre v-else-if="snapshot">{{ snapshot.config.plan ?? JSON.stringify(snapshot.config,null,2) }}</pre>
</template>
