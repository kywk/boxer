<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { request, type Flow } from './api'

interface RouteView {
  routeId: string; name: string; host?: string; path?: string; paths?: string[]
  flowId?: string; pluginId?: string; adoptable: boolean; readOnly: boolean; fingerprint?: string
}
const props = defineProps<{ base: string; flows: Flow[]; publish: boolean; plugin?: string }>()
const emit = defineEmits<{ open: [id: string] }>()
const routes = ref<RouteView[]>([])
const draftId = ref('')
const busy = ref(false)
const error = ref('')
const target = ref<RouteView>()

async function load() {
  busy.value = true
  error.value = ''
  try {
    if (props.plugin) {
      const { data } = await request<RouteView>(props.base + '/instances/' + encodeURIComponent(props.plugin))
      if (data.flowId && !data.readOnly && !data.adoptable) emit('open', data.flowId)
      else routes.value = [data]
    } else routes.value = (await request<RouteView[]>(props.base + '/routes')).data
  } catch (e) { error.value = String(e) }
  finally { busy.value = false }
}

async function adopt() {
  if (!target.value || !draftId.value || !props.publish || busy.value) return
  const { routeId, fingerprint } = target.value
  busy.value = true
  error.value = ''
  try {
    const { data } = await request<{flowId:string}>(props.base + '/adoptions',
      { flowId: draftId.value, routeId, fingerprint, confirm: true })
    emit('open', data.flowId)
  } catch (e) { error.value = String(e) }
  finally { busy.value = false }
}
onMounted(load)
</script>

<template>
  <section class="card stack">
    <h2>Kong 路由與外掛實例</h2>
    <p v-if="busy">正在核對路由…</p>
    <p v-if="error" role="alert" class="warning">{{ error }}</p>
    <p v-else-if="!busy && !routes.length">目前沒有可見的路由。</p>
    <div v-for="route in routes" :key="route.routeId" class="row">
      <strong>{{ route.name || route.routeId }}</strong>
      <code class="grow">{{ route.host }}{{ route.path || route.paths?.join('、') }}</code>
      <button v-if="route.flowId && !route.adoptable && !route.readOnly" :disabled="busy"
        @click="emit('open', route.flowId)">開啟流程</button>
      <button v-else-if="route.adoptable && publish" :disabled="busy"
        @click="target = route; draftId = route.flowId || ''">接入草稿</button>
      <small v-else>唯讀</small>
    </div>
    <form v-if="target" class="stack notice" @submit.prevent="adopt">
      <p>接入 GET {{ target.host }}{{ target.path }}。發布後，Boxer 會直接回應符合此路由的請求。</p>
      <label>選擇主機與路徑完全相同的草稿
        <select v-model="draftId" :disabled="busy || !!target.flowId" required>
          <option value="">請選擇</option>
          <option v-for="flow in flows.filter(f => target?.flowId ? f.flowId === target.flowId : !f.activeRevision)"
            :key="flow.flowId" :value="flow.flowId">{{ flow.name }} · {{ flow.flowId }}</option>
        </select>
      </label>
      <div class="row">
        <button type="button" :disabled="busy" @click="target = undefined">取消</button>
        <button class="primary" :disabled="busy || !draftId">確認接入</button>
      </div>
    </form>
  </section>
</template>
