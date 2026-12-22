<script setup lang="ts">
import { computed, onMounted, onUnmounted, shallowRef } from 'vue'
import { ApiError, management, segment, type Binding, type Draft, type Preview,
  type Revision, type Snapshot, type Workspace } from './management'
import { useDeployment } from './useDeployment'

import Editor from '../prototype/Editor.vue'
import { downloadYaml } from '../prototype/localFile'
import type { Host } from '../manager/hosts'
import LocaleSelect from '../i18n/LocaleSelect.vue'
import { t, type MessageKey } from '../i18n'

const host = shallowRef<Host>()
const params = new URLSearchParams(location.search)
const workspace = params.get('workspaceId')
const target = params.get('targetId')
const instance = params.get('instanceId')
const route = params.get('routeId')
const workspaces = shallowRef<Workspace[]>([])
const bindings = shallowRef<Binding[]>([])
const snapshot = shallowRef<Snapshot>()
const draft = shallowRef<Draft>()
const revisions = shallowRef<Revision[]>([])
const revision = shallowRef('')
const source = shallowRef('')
const preview = shallowRef<Preview>()
const confirmed = shallowRef(false)
const reconcileReason = shallowRef('')
const reason = shallowRef('')
const busy = shallowRef(false)
const error = shallowRef('')
const denied = shallowRef(false)
const now = shallowRef(Date.now())
const jobId = shallowRef(params.get('deploymentId') ?? '')
const { request, openInstance } = management()
const fromManager = params.get('from') === 'manager'
const closePage = () => window.close()
let flow = ''
const deployment = useDeployment(request, workspace ? '/' + encodeURIComponent(workspace) : '')
const { job, locked, pending } = deployment
const dirty = computed(() => source.value !== (draft.value?.sourceYaml ?? snapshot.value?.sourceYaml ?? ''))
const stale = computed(() => !!draft.value && draft.value.baseRevision !== snapshot.value?.baseRevision)
const expired = computed(() => !(Date.parse(preview.value?.expiresAt ?? '') > now.value))
const restrictions = ['DEPLOYMENT_PENDING', 'ROLE', 'UNSUPPORTED_SCOPE', 'TARGET_UNSUPPORTED', 'NO_WRITE_PROOF',
  'UNVERIFIED_SOURCE', 'INVALID_BASE', 'DEPENDENCY_DENIED', 'REMOTE_DRIFT']
const restriction = (code: string) => restrictions.includes(code) ? t(`managed.r.${code}` as MessageKey) : code
const readOnlyReasons = () => snapshot.value!.restrictions.map(restriction).join(t('managed.listSep')) || t('managed.noWrite')
const jobState = (status: string) =>
  t(status === 'ACTIVE' ? 'managed.active' : status === 'FAILED' ? 'managed.failed' : 'managed.notConfirmed')
function can(action: string) {
  const s = snapshot.value
  return !!s?.capabilities.includes(action) && (action === 'export' ||
    (!denied.value && !s.restrictions.length && s.mode === 'aggregate'))
}
function resetPreview() {
  preview.value = undefined
  confirmed.value = false
  reason.value = ''
}
async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await action()
  } catch (e) {
    resetPreview()
    if (e instanceof ApiError && [401, 403, 412].includes(e.status)) denied.value = true
    error.value = e instanceof Error ? e.message : t('managed.requestFailed')
  } finally {
    busy.value = false
  }
}
async function load() {
  if (window !== window.top) throw new Error(t('managed.topOnly'))
  if (fromManager && !(workspace && instance && target && route)) throw new Error(t('managed.incompleteLocation'))
  if (!workspace && !instance && !target && !route) {
    workspaces.value = await request<Workspace[]>('')
    return
  }
  if (!workspace || (!!target !== !!instance) || (route && !instance)) throw new Error(t('managed.missingLocation'))
  const scope = '/' + segment(workspace)
  if (!instance || !target) {
    bindings.value = (await request<Binding[]>(scope + '/flows')).filter(b => b.targetId && b.instanceId && b.routeId)
    return
  }
  const opened = await openInstance(scope, target, instance, route)
  const s = opened.snapshot
  flow = opened.flow
  draft.value = opened.draft
  source.value = draft.value?.sourceYaml ?? s.sourceYaml ?? ''
  snapshot.value = s
  if (source.value) {
    host.value = {
      id: 'managed', name: s.flowId, source: source.value,
      get writable() { return can('draft') && !busy.value && !revision.value },
      session: {
        text: source.value,
        update(text) {
          source.value = text
          resetPreview()
        },
      },
    }
  }
  revisions.value = await request<Revision[]>(flow + '/revisions')
  if (jobId.value) await deployment.refresh(s, jobId.value)
}
function link(b: Binding) {
  return '?' + new URLSearchParams({ mode: 'managed', workspaceId: workspace!, targetId: b.targetId,
    instanceId: b.instanceId, routeId: b.routeId })
}
async function save() {
  resetPreview()
  const headers: Record<string, string> = draft.value
    ? { 'If-Match': '"' + draft.value.draftVersion + '"' } : { 'If-None-Match': '*' }
  draft.value = await request<Draft>(flow + '/draft', {
    sourceYaml: source.value, baseRevision: snapshot.value!.baseRevision,
  }, headers)
}
async function validate() {
  resetPreview()
  const { targetId, baseline, environmentVersion } = snapshot.value!
  preview.value = await request<Preview>(flow + '/validate', {
    targetId, baseline, environmentVersion,
    ...(revision.value ? { revisionId: revision.value } : { draftVersion: draft.value!.draftVersion }),
  })
  now.value = Date.now()
}
async function send(kind: 'publish' | 'retry' | 'reconcile') {
  const s = snapshot.value!
  const id = preview.value?.previewId
  const note = reason.value.trim()
  if (kind === 'publish' && (!id || !confirmed.value || !note || locked.value ||
    !(Date.parse(preview.value!.expiresAt!) > Date.now()))) return
  resetPreview()
  if (kind === 'retry') await deployment.submit(s, pending.value!)
  else if (kind === 'publish') await deployment.publish(s, id!, note)
  else await deployment.reconcile(s, job.value!.deploymentId, reconcileReason.value)
  jobId.value = job.value!.deploymentId
  const url = new URL(location.href)
  url.searchParams.set('deploymentId', jobId.value)
  history.replaceState(null, '', url)
}
function protect(event: BeforeUnloadEvent) {
  if (dirty.value || pending.value) {
    event.preventDefault()
    event.returnValue = true
  }
}
let timer: number
onMounted(() => {
  timer = window.setInterval(() => { now.value = Date.now() }, 1000)
  window.addEventListener('beforeunload', protect)
  run(load)
})
onUnmounted(() => {
  clearInterval(timer)
  window.removeEventListener('beforeunload', protect)
})
</script>

<template>
  <main class="bx">
    <header>
      <strong class="brand">{{ t('managed.brand') }}</strong>
      <a v-if="!fromManager" href="?mode=managed">{{ t('managed.workspaces') }}</a>
      <a v-if="workspace && !fromManager" :href="'?mode=managed&workspaceId=' + encodeURIComponent(workspace)">{{ workspace }}</a>
      <span v-if="fromManager">{{ workspace }}</span>
      <span class="fill"></span>
      <button v-if="fromManager" :disabled="busy" @click="closePage">{{ t('managed.closeAndReturn') }}</button>
      <small v-if="fromManager">{{ t('managed.closeHint') }}</small>
      <span role="status">{{ busy ? t('managed.busy') : '' }}</span>
      <LocaleSelect />
      <a v-if="error.startsWith('401')" href="/api/v1/auth/login" target="_blank" rel="noopener">{{ t('managed.signIn') }}</a>
    </header>
    <div class="content">
      <p v-if="error" class="bad" role="alert">{{ error }}</p>
      <template v-if="!snapshot && !busy && !error">
        <h2>{{ workspace ? t('managed.chooseInstance') : t('managed.chooseWorkspace') }}</h2>
        <p v-for="w in workspaces" :key="w.id">
          <a :href="'?mode=managed&workspaceId=' + encodeURIComponent(w.id)">{{ w.name }} · {{ w.role }}</a>
        </p>
        <p v-for="b in bindings" :key="b.flowId"><a :href="link(b)">{{ b.targetId }} / {{ b.flowId }} · {{ b.instanceId }}</a></p>
        <p v-if="!bindings.length && !workspaces.length">{{ t('managed.empty') }}</p>
      </template>
      <template v-if="snapshot">
        <h2>{{ snapshot.targetId }} / {{ snapshot.flowId }} · {{ snapshot.mode }}</h2>
        <p>{{ t('managed.instanceRoute',{instance:instance ?? '',route:snapshot.routeId}) }}</p>
        <p>{{ t('managed.versions',{revision:snapshot.baseRevision,env:snapshot.environmentVersion,caps:snapshot.capabilities.join(t('managed.listSep'))}) }}</p>
        <p v-if="!can('draft')" class="bad">{{ t('managed.readOnly',{reasons:readOnlyReasons()}) }}</p>
        <div>
          <h3>{{ t('managed.sharedDraft',{version:draft?.draftVersion ?? t('managed.notCreated'),state:dirty ? t('managed.unsavedSuffix') : ''}) }}</h3>
            <p v-if="stale" class="bad">{{ t('managed.staleDraft',{revision:draft?.baseRevision ?? ''}) }}</p>
            <details v-if="snapshot.sourceYaml"><summary>{{ t('managed.compareLive') }}</summary><pre>{{ snapshot.sourceYaml }}</pre></details>
            <p v-if="!draft && !snapshot.sourceYaml">{{ t('managed.noSource') }}</p>
            <Editor v-if="host" :host="host" :inert="busy || !!revision">
              <template #identity><b>{{ snapshot.flowId }} · {{ dirty ? t('managed.unsaved') : t('managed.managedSource') }}</b></template>
            </Editor>
            <div class="actions">
              <button :disabled="!can('export') || !source" @click="downloadYaml('composition.yaml', source)">{{ t('common.exportYaml') }}</button>
              <button :disabled="busy || !!revision || !can('draft') || !source || (!!draft && !dirty && !stale)" @click="run(save)">{{ t('editor.saveDraft') }}</button>
            </div>
            <pre v-if="draft?.diagnostics?.length">{{ draft.diagnostics }}</pre>
        </div>
        <div class="columns">
          <section>
            <h3>{{ t('managed.validatePublish') }}</h3>
            <p>{{ t('managed.scopeNote') }}</p>
            <div class="actions">
              <select v-model="revision" :aria-label="t('managed.validateSource')" :disabled="busy" @change="resetPreview">
                <option value="">{{ t('managed.sharedDraftOption') }}</option>
                <option v-for="r in revisions" :key="r.revisionId" :value="r.revisionId">{{ r.revisionId }} · {{ r.actor }} · {{ r.recordedAt }}</option>
              </select>
              <button :disabled="busy || locked || !can('validate') || (!revision && (!draft || dirty || stale))" @click="run(validate)">{{ t('managed.validateDiff') }}</button>
            </div>
            <template v-if="preview">
              <p>{{ t('managed.artifact',{hash:preview.artifactHash ?? t('managed.notGenerated')}) }}</p>
              <pre v-if="preview.issues?.length">{{ preview.issues }}</pre>
              <details v-if="preview.tests"><summary>{{ t('managed.testResults') }}</summary><pre>{{ preview.tests }}</pre></details>
              <div v-for="d in preview.diff" :key="d.nodeId + ':' + d.field">
                <b>{{ d.nodeId }} · {{ d.field }}</b>
                <pre class="before">− {{ d.before }}</pre><pre class="after">+ {{ d.after }}</pre>
              </div>
              <p v-if="!preview.publishable || !preview.previewId || !preview.diff?.length">{{ t('managed.nothingToPublish') }}</p>
              <p v-else-if="expired">{{ t('managed.previewExpired') }}</p>
              <p v-else-if="!can('publish')">{{ t('managed.needPublish') }}</p>
              <template v-else>
                <p>{{ t('managed.validUntil',{time:preview.expiresAt ?? ''}) }}</p>
                <label><input v-model="confirmed" type="checkbox"> {{ t('managed.confirmDiff',{version:revision || draft?.draftVersion || ''}) }}</label>
                <div class="actions">
                  <input v-model.trim="reason" :aria-label="t('managed.publishReason')" :placeholder="t('managed.publishReason')">
                  <button class="primary" :disabled="busy || locked || !confirmed || !reason" @click="run(() => send('publish'))">{{ t('managed.queue') }}</button>
                </div>
              </template>
            </template>
          </section>
          <section>
            <h3>{{ t('managed.tracking') }}</h3>
            <div class="actions">
              <input v-model.trim="jobId" :aria-label="t('managed.deploymentId')" :placeholder="t('managed.deploymentId')" :disabled="busy || locked">
              <button :disabled="busy || !!pending || !jobId" @click="run(() => deployment.refresh(snapshot!, jobId))">{{ t('managed.refresh') }}</button>
            </div>
            <template v-if="pending">
              <p class="bad">{{ t('managed.unconfirmed') }}</p>
              <button :disabled="busy || denied" @click="run(() => send('retry'))">{{ t('managed.retrySame') }}</button>
            </template>
            <template v-if="job">
              <p role="status">{{ job.status }} · {{ jobState(job.status) }}</p>
              <pre>{{ job }}</pre>
              <template v-if="['UNKNOWN', 'PARTIAL'].includes(job.status)">
                <p class="bad">{{ t('managed.frozen') }}</p>
                <div class="actions">
                  <input v-model.trim="reconcileReason" :aria-label="t('managed.reconcileReason')" :placeholder="t('managed.reconcileReason')">
                  <button :disabled="busy || denied || !job.actions?.includes('reconcile') || !reconcileReason || !!pending" @click="run(() => send('reconcile'))">{{ t('managed.reconcile') }}</button>
                </div>
              </template>
            </template>
          </section>
        </div>
      </template>
    </div>
  </main>
</template>

<style scoped>
.content { max-width:1280px; margin:auto; padding:16px 24px; overflow-wrap:anywhere }
.columns { display:grid; grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); gap:18px }
.columns section { background:var(--surface); padding:18px; border:1px solid var(--line); border-radius:10px; min-width:0 }
.columns h3 { margin-top:8px }
.columns pre { white-space:pre-wrap; overflow-wrap:anywhere; padding:10px; background:var(--bg) }
.actions { display:flex; gap:8px; flex-wrap:wrap; margin:12px 0 20px }
.content > div > details pre { white-space:pre-wrap }
.before, .bad { color:var(--error) }
.after { color:var(--ok) }
@media(max-width:850px) { .columns { grid-template-columns: minmax(0, 1fr) } }
</style>
