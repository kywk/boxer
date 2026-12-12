<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { request, root, type Workspace, type Flow, type Draft, type Service } from './api'
import Catalog from './Catalog.vue'
import Designer from './Designer.vue'
import './managed.css'

const spaces = ref<Workspace[]>([])
const workspaceId = ref('')
const workspace = computed(() => spaces.value.find(w => w.id === workspaceId.value))
const canEdit = computed(() => ['Developer', 'Publisher', 'Admin'].includes(workspace.value?.role ?? ''))
const base = computed(() => root + '/' + encodeURIComponent(workspaceId.value))
const flows = ref<Flow[]>([])
const selected = ref<Flow>()
const services = ref<Service[]>([])
const draft = ref<Draft>()
const etag = ref('')
const busy = ref(false)
const error = ref('')
const creating = ref(false)
const catalogOpen = ref(false)
const form = ref({ name: 'Overview', trigger: { method: 'GET', host: 'api.example.test', path: '/customers/{id}/overview' } })
const dev = import.meta.env.DEV

async function run(action: () => Promise<void>) {
  busy.value = true
  error.value = ''
  try { await action() }
  catch (e) { error.value = String(e) }
  finally { busy.value = false }
}

async function list() {
  catalogOpen.value = false
  selected.value = undefined
  draft.value = undefined
  creating.value = false
  flows.value = []
  if (!spaces.value.length) {
    spaces.value = (await request<Workspace[]>(root)).data
    workspaceId.value = spaces.value[0]?.id ?? ''
  }
  if (workspaceId.value) flows.value = (await request<Flow[]>(base.value + '/flows')).data
}

async function open(flow: Flow) {
  const [result, catalog] = await Promise.all([
    request<Draft>(base.value + '/flows/' + encodeURIComponent(flow.flowId) + '/draft'),
    request<Service[]>(base.value + '/services'),
  ])
  selected.value = flow
  services.value = catalog.data
  draft.value = result.data
  etag.value = result.etag ?? ''
}

async function create() {
  const { data } = await request<{ flowId: string }>(base.value + '/flows', form.value)
  const flow = { flowId: data.flowId, name: form.value.name, activeRevision: null }
  flows.value.push(flow)
  creating.value = false
  await open(flow)
}
onMounted(() => run(list))
</script>

<template>
  <main class="managed">
    <header class="bar row">
      <strong class="brand"><b>Ｂ</b> Boxer</strong>
      <select v-model="workspaceId" aria-label="工作區" :disabled="busy || !!selected" @change="run(list)">
        <option v-for="w in spaces" :key="w.id" :value="w.id">{{ w.name }}</option>
      </select>
      <span>{{ workspace?.role }}</span>
      <span class="grow"></span>
      <small v-if="dev">本機開發模式</small>
      <a href="?prototype" target="_blank" rel="noopener">原型編輯器 ↗</a>
    </header>
    <section v-if="!selected" class="home">
      <p class="eyebrow">WORKSPACE / {{ workspace?.name }}</p>
      <div class="row">
        <h1 class="grow">聚合端點</h1>
        <button v-if="workspace" :disabled="busy" :aria-expanded="catalogOpen" @click="catalogOpen = !catalogOpen">服務目錄</button>
        <button v-if="canEdit" class="primary" :disabled="busy" @click="creating = true">＋ 新建端點</button>
      </div>
      <p v-if="busy" role="status">正在載入…</p>
      <div v-else-if="error" class="warning" role="alert">{{ error }} <button @click="run(list)">重新載入</button></div>
      <Catalog v-if="catalogOpen && workspace" :key="base" :base="base" :admin="workspace.role === 'Admin'" />
      <form v-if="creating" class="card stack" @submit.prevent="run(create)">
        <h2>建立草稿</h2>
        <label>端點名稱<input v-model.trim="form.name" required /></label>
        <div class="row">
          <label>方法<select v-model="form.trigger.method"><option>GET</option></select></label>
          <label class="grow">主機<input v-model.trim="form.trigger.host" required /></label>
          <label class="grow">路徑<input v-model.trim="form.trigger.path" required pattern="/.*" /></label>
        </div>
        <div class="row"><button type="button" @click="creating = false">取消</button>
          <button class="primary" :disabled="busy || !form.name">建立並編輯</button></div>
      </form>
      <div v-if="flows.length" class="card">
        <button v-for="flow in flows" :key="flow.flowId" class="entry row" :disabled="busy" @click="run(() => open(flow))">
          <span class="badge">GET</span><strong>{{ flow.name }}</strong>
          <code class="grow">{{ flow.flowId }}</code>
          <span>{{ flow.activeRevision ? '線上 v' + flow.activeRevision : '尚未發布' }}</span> →
        </button>
      </div>
      <div v-else-if="!busy && !error && !creating" class="card empty">
        <h2>{{ workspace ? '尚無聚合端點' : '沒有可用的工作區' }}</h2>
        <p v-if="canEdit">新建端點後，可編排 1 至 30 個服務節點並模擬回應。首次發布才會建立路由。</p>
      </div>
    </section>
    <Designer v-else-if="draft && workspace" :base="base" :flow="selected" :initial="draft" :etag="etag"
      :services="services" :can-edit="canEdit" :can-publish="['Publisher', 'Admin'].includes(workspace.role)"
      @close="run(list)" />
  </main>
</template>
