<script setup lang="ts">
import { shallowRef, onUnmounted } from 'vue'
import Editor from '../prototype/Editor.vue'
import { accepts, channel } from '../../manager-integration/protocol.js'
import { composition, changes } from './aggregate'
import type { Host } from './hosts'
import { t } from '../i18n'

const instanceId = new URL(location.href).searchParams.get('instanceId')
const snapshot = shallowRef()
const host = shallowRef<Host>()
const review = shallowRef<ReturnType<typeof changes>>()
const preview = shallowRef(false)
const busy = shallowRef(false)
const blocked = shallowRef(false)
const note = shallowRef(t('manager.waiting'))
const send = (type:string, extra = {}) => parent.postMessage({
  channel, instanceId, type, version:snapshot.value?.version, ...extra,
}, location.origin)

function receive(event:MessageEvent) {
  if (!accepts(event,parent,location.origin,instanceId)) return
  const data = event.data
  if (snapshot.value) {
    if (!busy.value || !['saved','failed','cancel'].includes(data.type)) return
    busy.value = false
    if (data.type === 'cancel') { note.value = t('manager.cancelled'); return }
    if (data.type === 'failed') {
      blocked.value = true
      note.value = data.message
      return
    }
  } else if (data.type !== 'init') return
  snapshot.value = data
  preview.value = false
  host.value = undefined
  if (!data.route) { note.value = t('manager.legacyPlan'); return }
  try {
    const source = composition(data)
    host.value = {
      id:[data.workspace,data.routeId,instanceId].join('/'), name:data.route.name, source,
      writable:true, session:{text:data.draft ?? source, update:text => {
        review.value = undefined
        send('draft',{text})
      }},
    }
    note.value = data.type === 'saved' ? t('manager.savedVerified') : t('manager.rebuilt')
  } catch { note.value = t('manager.cannotVerify') }
}
function compare() {
  preview.value = true
  review.value = undefined
  try {
    review.value = changes(host.value!.source!,host.value!.session!.text,snapshot.value)
    if (!blocked.value) note.value = review.value.diff.length ? t('manager.reviewChanges') : t('manager.noDiff')
  } catch { if (!blocked.value) note.value = t('manager.outOfScope') }
}
function save() {
  if (busy.value || blocked.value || !snapshot.value.writable || !review.value?.diff.length || review.value.draft !== host.value?.session?.text) return
  busy.value = true
  send('save',{nodes:review.value.nodes,text:review.value.draft})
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
} else note.value = t('manager.openFromManager')
</script>

<template>
  <header v-if="!host || preview">
    <button :disabled="busy" @click="send('close')">{{ t('common.backToInstance') }}</button>
    <strong>{{ snapshot?.route?.name ?? instanceId }}</strong>
    <span role="status">{{ note }}</span>
    <span class="fill"></span>
    <button v-if="preview" :disabled="busy" @click="preview=false">{{ t('manager.continue') }}</button>
    <button v-if="snapshot" @click="download">{{ host ? t('common.exportYaml') : t('manager.exportConfig') }}</button>
  </header>
  <section v-if="host && preview" class="preview">
    <p>{{ host.id }}</p>
    <p>{{ t('manager.bindingNote') }} {{ snapshot.flowEditing ? t('manager.flowEditing') : t('manager.jqOnly') }}</p>
    <pre>{{ JSON.stringify(snapshot.config.services,null,2) }}</pre>
    <div v-if="!review" class="compare"><pre>{{ host.source }}</pre><pre>{{ host.session?.text }}</pre></div>
    <article v-for="row in review?.diff" :key="row.field">
      <h3>{{ row.field }}</h3>
      <div class="compare"><pre>{{ t('manager.live') + '\n' + JSON.stringify(row.before,null,2) }}</pre><pre>{{ t('manager.draft') + '\n' + JSON.stringify(row.after,null,2) }}</pre></div>
    </article>
    <button v-if="snapshot.writable && !blocked && review?.diff.length" class="primary"
      :disabled="busy" @click="save">{{ busy ? t('manager.verifying') : t('manager.saveToInstance') }}</button>
    <p v-if="!snapshot.writable">{{ t('manager.previewOnly') }}</p>
  </section>
  <div v-if="host" v-show="!preview">
    <Editor :key="snapshot.version" :host="host">
      <template #identity="{ changed, failed }">
        <button class="return" @click="send('close')">{{ t('common.backToInstance') }}</button>
        <strong class="route-name" :title="snapshot.workspace + ' / ' + host.name">{{ host.name }}</strong>
        <small v-if="failed" class="bad" role="alert">{{ t('manager.draftSaveFailed') }}</small>
        <small v-else-if="!snapshot.writable">{{ t('manager.exportOnly') }}</small>
        <small v-else-if="changed" role="status">{{ t('manager.draft') }}</small>
        <small v-else-if="snapshot.type === 'saved'" role="status">{{ t('manager.saved') }}</small>
      </template>
      <template #actions>
        <button @click="download">{{ t('common.exportYaml') }}</button>
        <button class="primary" @click="compare">{{ t('manager.previewDiff') }}</button>
      </template>
    </Editor>
  </div>
  <pre v-else-if="snapshot">{{ snapshot.config.plan ?? JSON.stringify(snapshot.config,null,2) }}</pre>
</template>
