<script setup lang="ts">
import { computed, onMounted, onUnmounted, shallowRef } from 'vue'
import { ApiError, management, segment, type Binding, type Draft, type Preview,
  type Revision, type Snapshot, type Workspace } from './management'
import { useDeployment } from './useDeployment'

import Editor from '../prototype/Editor.vue'
import { downloadYaml } from '../prototype/localFile'
import type { Host } from '../manager/hosts'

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
const { request } = management()
const fromManager = params.get('from') === 'manager'
const closePage = () => window.close()
let flow = ''
const deployment = useDeployment(request, workspace ? '/' + encodeURIComponent(workspace) : '')
const { job, locked, pending } = deployment
const dirty = computed(() => source.value !== (draft.value?.sourceYaml ?? snapshot.value?.sourceYaml ?? ''))
const stale = computed(() => !!draft.value && draft.value.baseRevision !== snapshot.value?.baseRevision)
const expired = computed(() => !(Date.parse(preview.value?.expiresAt ?? '') > now.value))
const restrictions: Record<string, string> = {
  ROLE: '角色僅可檢視', UNSUPPORTED_SCOPE: '實例範圍不支援', TARGET_UNSUPPORTED: '目標需由部署管線處理',
  NO_WRITE_PROOF: '缺少安全寫入證明', UNVERIFIED_SOURCE: '來源未核對', INVALID_BASE: '基準無效',
  DEPENDENCY_DENIED: '相依服務未獲授權', REMOTE_DRIFT: '線上設定已變更',
}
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
    error.value = e instanceof Error ? e.message : '請求失敗'
  } finally {
    busy.value = false
  }
}
async function load() {
  if (window !== window.top) throw new Error('受管編輯器僅支援全頁開啟')
  if (fromManager && !(workspace && instance && target && route)) throw new Error('Manager 定位資訊不完整')
  if (!workspace && !instance && !target && !route) {
    workspaces.value = await request<Workspace[]>('')
    return
  }
  if (!workspace || (!!target !== !!instance) || (route && !instance)) throw new Error('缺少實例定位資訊')
  const scope = '/' + segment(workspace)
  if (!instance || !target) {
    bindings.value = (await request<Binding[]>(scope + '/flows')).filter(b => b.targetId && b.instanceId && b.routeId)
    return
  }
  const s = await request<Snapshot>(scope + '/targets/' + segment(target) + '/instances/' + segment(instance))
  if (s.targetId !== target || s.instanceId !== instance || !s.routeId || (route && s.routeId !== route)) {
    throw new Error('無法核對目標、實例或 Route')
  }
  flow = scope + '/flows/' + segment(s.flowId)
  try {
    draft.value = await request<Draft>(flow + '/draft')
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 404)) throw e
  }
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
      <strong class="brand">Boxer · 受管編輯器</strong>
      <a v-if="!fromManager" href="?mode=managed">工作區</a>
      <a v-if="workspace && !fromManager" :href="'?mode=managed&workspaceId=' + encodeURIComponent(workspace)">{{ workspace }}</a>
      <span v-if="fromManager">{{ workspace }}</span>
      <span class="fill"></span>
      <button v-if="fromManager" :disabled="busy" @click="closePage">關閉並返回原實例</button>
      <small v-if="fromManager">若無法自動關閉，請手動關閉此分頁。</small>
      <span role="status">{{ busy ? '處理中…' : '' }}</span>
      <a v-if="error.startsWith('401')" href="/api/v1/auth/login" target="_blank" rel="noopener">登入後重新載入</a>
    </header>
    <div class="content">
      <p v-if="error" class="bad" role="alert">{{ error }}</p>
      <template v-if="!snapshot && !busy && !error">
        <h2>{{ workspace ? '選擇受管實例' : '選擇工作區' }}</h2>
        <p v-for="w in workspaces" :key="w.id">
          <a :href="'?mode=managed&workspaceId=' + encodeURIComponent(w.id)">{{ w.name }} · {{ w.role }}</a>
        </p>
        <p v-for="b in bindings" :key="b.flowId"><a :href="link(b)">{{ b.targetId }} / {{ b.flowId }} · {{ b.instanceId }}</a></p>
        <p v-if="!bindings.length && !workspaces.length">沒有可用項目</p>
      </template>
      <template v-if="snapshot">
        <h2>{{ snapshot.targetId }} / {{ snapshot.flowId }} · {{ snapshot.mode }}</h2>
        <p>實例 {{ instance }}　Route {{ snapshot.routeId }}</p>
        <p>線上版本 {{ snapshot.baseRevision }}　環境 {{ snapshot.environmentVersion }}　權限 {{ snapshot.capabilities.join('、') }}</p>
        <p v-if="!can('draft')" class="bad">唯讀 · {{ snapshot.restrictions.map(r => restrictions[r] ?? r).join('、') || '缺少寫入權限或須重新載入' }}</p>
        <div>
          <h3>共用草稿 · {{ draft?.draftVersion ?? '尚未建立' }} {{ dirty ? '（未儲存）' : '' }}</h3>
            <p v-if="stale" class="bad">草稿基於 {{ draft?.baseRevision }}，請比對線上來源再儲存。</p>
            <details v-if="snapshot.sourceYaml"><summary>比對線上來源</summary><pre>{{ snapshot.sourceYaml }}</pre></details>
            <p v-if="!draft && !snapshot.sourceYaml">服務未提供來源</p>
            <Editor v-if="host" :host="host" :inert="busy || !!revision">
              <template #identity><b>{{ snapshot.flowId }} · {{ dirty ? '未儲存' : '受管來源' }}</b></template>
            </Editor>
            <div class="actions">
              <button :disabled="!can('export') || !source" @click="downloadYaml('composition.yaml', source)">匯出 YAML</button>
              <button :disabled="busy || !!revision || !can('draft') || !source || (!!draft && !dirty && !stale)" @click="run(save)">儲存草稿</button>
            </div>
            <pre v-if="draft?.diagnostics?.length">{{ draft.diagnostics }}</pre>
        </div>
        <div class="columns">
          <section>
            <h3>驗證與發布</h3>
            <p>僅允許修改既有 jq 程式與 response 狀態碼。回復歷史版本不會覆寫草稿。</p>
            <div class="actions">
              <select v-model="revision" aria-label="驗證來源" :disabled="busy" @change="resetPreview">
                <option value="">共用草稿</option>
                <option v-for="r in revisions" :key="r.revisionId" :value="r.revisionId">{{ r.revisionId }} · {{ r.actor }} · {{ r.recordedAt }}</option>
              </select>
              <button :disabled="busy || locked || !can('validate') || (!revision && (!draft || dirty || stale))" @click="run(validate)">驗證差異</button>
            </div>
            <template v-if="preview">
              <p>產物 {{ preview.artifactHash ?? '未產生' }}</p>
              <pre v-if="preview.issues?.length">{{ preview.issues }}</pre>
              <details v-if="preview.tests"><summary>測試結果</summary><pre>{{ preview.tests }}</pre></details>
              <div v-for="d in preview.diff" :key="d.nodeId + ':' + d.field">
                <b>{{ d.nodeId }} · {{ d.field }}</b>
                <pre class="before">− {{ d.before }}</pre><pre class="after">+ {{ d.after }}</pre>
              </div>
              <p v-if="!preview.publishable || !preview.previewId || !preview.diff?.length">無可發布差異</p>
              <p v-else-if="expired">預覽已過期，請重新驗證。</p>
              <p v-else-if="!can('publish')">需要發布權限</p>
              <template v-else>
                <p>有效至 {{ preview.expiresAt }}</p>
                <label><input v-model="confirmed" type="checkbox"> 已確認 {{ revision || draft?.draftVersion }} 的差異</label>
                <div class="actions">
                  <input v-model.trim="reason" aria-label="發布原因" placeholder="發布原因">
                  <button class="primary" :disabled="busy || locked || !confirmed || !reason" @click="run(() => send('publish'))">排入部署</button>
                </div>
              </template>
            </template>
          </section>
          <section>
            <h3>部署追蹤</h3>
            <div class="actions">
              <input v-model.trim="jobId" aria-label="部署 ID" placeholder="部署 ID" :disabled="busy || locked">
              <button :disabled="busy || !!pending || !jobId" @click="run(() => deployment.refresh(snapshot!, jobId))">更新狀態</button>
            </div>
            <template v-if="pending">
              <p class="bad">回應未確認，已暫停新發布。</p>
              <button :disabled="busy || !can('publish')" @click="run(() => send('retry'))">同鍵重試原請求</button>
            </template>
            <template v-if="job">
              <p role="status">{{ job.status }} · {{ job.status === 'ACTIVE' ? '已生效，請重新載入基準' : job.status === 'FAILED' ? '部署失敗' : '尚未確認全節點生效' }}</p>
              <pre>{{ job }}</pre>
              <template v-if="['UNKNOWN', 'PARTIAL'].includes(job.status)">
                <p class="bad">已凍結發布。查證只讀回狀態，不重送外掛修改。</p>
                <div class="actions">
                  <input v-model.trim="reconcileReason" aria-label="查證原因" placeholder="查證原因">
                  <button :disabled="busy || !can('publish') || !reconcileReason || !!pending" @click="run(() => send('reconcile'))">重新查證</button>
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
