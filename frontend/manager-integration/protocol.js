import {checkJq, validateGraph} from './graph.js'
import { t } from './i18n.js'
export const channel = 'boxer.manager.v1'
const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/

export function accepts(event, peer, origin, instanceId) {
  const data = event.data
  return !!peer && event.source === peer && origin !== 'null' && event.origin === origin &&
    data?.channel === channel && uuid.test(instanceId) && data.instanceId === instanceId
}

export function target(url, base, oss = false) {
  if (!url.pathname.startsWith(base)) return
  const parts = url.pathname.slice(base.length).replace(/\/$/, '').split('/')
  if (parts.at(-1) === (oss ? 'edit' : 'update')) parts.pop()
  if (oss && parts.length !== 3) return
  if (parts.length === 3) parts.unshift('default')
  const [workspace, plugins, name, instanceId] = parts
  if (parts.length !== 4 || plugins !== 'plugins' || name !== 'boxer' ||
      !/^[\w-]+$/.test(workspace) || !uuid.test(instanceId)) return
  const routes = url.searchParams.getAll('routeId')
  if (routes.length > 1 || (routes.length && !uuid.test(routes[0])) ||
      ['consumerId','consumerGroupId','serviceId'].some(key => url.searchParams.has(key))) return
  return { workspace, instanceId, routeId: routes[0] }
}

export function endpoint(k, location, context, oss = false) {
  const port = location.protocol === 'https:' ? k.ADMIN_API_SSL_PORT : k.ADMIN_API_PORT
  const address = k.ADMIN_API_URL || location.hostname + ':' + port
  const api = new URL(/^https?:\/\//.test(address) ? address : location.protocol + '//' + address)
  if (api.protocol !== location.protocol || api.username || api.password || api.search || api.hash)
    throw Error(t('protocol.adminApi'))
  api.pathname = api.pathname.replace(/\/$/, '') + (oss ? '' : '/' + context.workspace) + '/plugins/' + context.instanceId
  return api
}

export async function readBinding(api, context, signal) {
  const res = await fetch(api, { credentials: 'include', redirect: 'error', cache: 'no-store', signal })
  if (res.status === 401 || res.status === 403) throw Error(t('protocol.denied'))
  if (res.status !== 200) throw Error(t('protocol.readFailed', {status:res.status}))
  const p = await res.json()
  if (p.name !== 'boxer' || p.id !== context.instanceId || !uuid.test(p.route?.id) ||
      (context.routeId && p.route.id !== context.routeId) || p.service || p.consumer || p.consumer_group ||
      !Number.isSafeInteger(p.updated_at)) throw Error(t('protocol.badInstance'))
  return { res, p }
}

export async function read(api, context, signal, authorized = false) {
  const { res, p } = await readBinding(api, context, signal)
  const { plan, plan_hash } = p.config || {}
  if (['aggregate','proxy'].includes(p.config?.mode)) {
    const routeURL = new URL(api)
    routeURL.pathname = routeURL.pathname.replace(/plugins\/[^/]+$/, 'routes/' + p.route.id)
    const response = await fetch(routeURL, { credentials:'include', redirect:'error', cache:'no-store', signal })
    if (response.status !== 200) throw Error(t('protocol.routeRead'))
    const route = await response.json()
    if (route.id !== p.route.id) throw Error(t('protocol.routeMismatch'))
    const etag = res.headers.get('ETag')
    let verified = false
    try {
      validateGraph(aggregate(p.config), route)
      verified = true
    } catch { /* Preserve unrecognized settings for JSON export only. */ }
    const writable = verified && p.config.mode === 'aggregate' && authorized === true && /^"[^"\s]+"$/.test(etag) &&
      res.headers.get('Boxer-Write') === 'conditional-patch'
    const version = await digest(canonical({api:String(api), p, route, etag}))
    return { ...context, routeId:route.id, route, version, etag, config:p.config,
      source:null, writable, flowEditing:writable && res.headers.get('Boxer-Flow') === 'v1', plugin:p }
  }
  if (['mode','path','services','nodes','method','upstream','timeoutMs','maxCalls','maxConcurrent'].some(key => p.config?.[key] != null) ||
      typeof plan !== 'string' || typeof plan_hash !== 'string' || !/^[a-f0-9]{64}$/.test(plan_hash)) throw Error(t('protocol.planFormat'))
  const hash = await digest(plan)
  if (hash !== plan_hash || JSON.parse(plan)?.planVersion !== 1) throw Error(t('protocol.planHash'))
  return { ...context, routeId: p.route.id, version: p.updated_at + '/' + hash,
    config: { plan, plan_hash }, source: null, writable: false }
}

async function digest(text) {
  if (!globalThis.crypto?.subtle) throw Error(t('protocol.https'))
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text))
  return Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2, '0')).join('')
}

export function canonical(value) {
  return JSON.stringify(value, (_, v) => v && typeof v === 'object' && !Array.isArray(v)
    ? Object.fromEntries(Object.keys(v).sort().map(k => [k,v[k]])) : v)
}

// Only Kong's optional record fields are nullable. Never strip map entries.
export function aggregate(config) {
  const compact = (record, nullable) => Object.fromEntries(Object.entries(record)
    .filter(([key,value]) => value !== null || !nullable.includes(key)))
  return { ...compact(config, ['plan','plan_hash','method','upstream','timeoutMs','maxCalls','maxConcurrent']), nodes:config.nodes.map(node => {
    const n = compact(node, ['service','method','path','inputs','jq','outputMode','status','headers','after','timeoutMs','retry',
      'then','else','cases','mode','key','branches'])
    if (n.retry && typeof n.retry === 'object' && !Array.isArray(n.retry))
      n.retry = compact(n.retry, ['backoffMs','exponential','jitter','safe'])
    return n
  }) }
}

export async function save(api, baseline, nodes, signal, authorized = () => true) {
  if (!baseline.writable || !baseline.route || !baseline.plugin || !Array.isArray(nodes)) throw Error(t('protocol.exportOnly'))
  const {workspace, instanceId, routeId} = baseline
  const context = {workspace, instanceId, routeId}
  nodes = structuredClone(nodes)
  const current = await read(api, context, signal, true)
  if (!current.writable || current.version !== baseline.version) throw Error(t('protocol.conflict'))
  const config = aggregate(current.config)
  if (!checkNodes(nodes, config.nodes, baseline.flowEditing && current.flowEditing).length) throw Error(t('protocol.noDiff'))
  if (!authorized()) throw Error(t('protocol.authChanged'))
  config.nodes = nodes
  validateGraph(config, current.route)
  const res = await fetch(api, {
    method:'PATCH', credentials:'include', redirect:'error', signal,
    headers:{'Content-Type':'application/json', 'If-Match':current.etag},
    body:JSON.stringify({config}),
  })
  if ([409,412,428].includes(res.status)) throw Error(t('protocol.conflict'))
  if ([401,403].includes(res.status)) throw Error(t('protocol.noSavePermission'))
  if (![200,204].includes(res.status)) throw Error(t('protocol.rejected', {status:res.status}))
  const after = await read(api, context, signal, true)
  const other = ({config, updated_at, ...rest}) => rest
  if (canonical(after.route) !== canonical(current.route) ||
      canonical(other(after.plugin)) !== canonical(other(current.plugin)) ||
      canonical(aggregate(after.config)) !== canonical(config))
    throw Error(t('protocol.rereadMismatch'))
  return after
}

// Only the local flow writer allows rewiring. Keep every original upstream,
// call parameter, execution constraint and response header immutable.
function checkFlow(nodes, original) {
  const flow = n => ['branch','switch','merge'].includes(n.type)
  const fixed = list => list.filter(n => !flow(n)).map(n => {
    if (!['jq','response'].includes(n.type)) return n
    const copy = {...n}
    delete copy.inputs
    delete copy[n.type === 'jq' ? 'jq' : 'status']
    return copy
  })
  if (!Array.isArray(nodes) || canonical(fixed(nodes)) !== canonical(fixed(original)))
    throw Error(t('protocol.flowOnly'))
  const old = new Map(original.map(n => [n.id,n]))
  const diff = []
  for (const node of nodes) {
    const prev = old.get(node.id)
    old.delete(node.id)
    if (!prev) diff.push({field:node.id, before:null, after:node})
    else for (const key of new Set([...Object.keys(prev),...Object.keys(node)])) {
      if (canonical(prev[key]) !== canonical(node[key]))
        diff.push({field:node.id+'.'+key, before:prev[key] ?? null, after:node[key] ?? null})
    }
  }
  for (const n of old.values()) diff.push({field:n.id,before:n,after:null})
  return diff
}

export function checkNodes(nodes, original, flowEditing = false) {
  if (flowEditing) return checkFlow(nodes, original)
  const expected = structuredClone(original)
  const diff = []
  if (!Array.isArray(nodes) || nodes.length !== expected.length) throw Error(t('protocol.nodeCount'))
  expected.forEach((node,i) => {
    const key = node.type === 'jq' ? 'jq' : node.type === 'response' ? 'status' : null
    if (!key) return
    const before = node[key], after = nodes[i][key]
    if (before === after) return
    if (key === 'jq') checkJq(after)
    else if (!Number.isInteger(after) || after < 200 || after > 599) throw Error(t('protocol.status'))
    node[key] = after
    diff.push({field:node.id+'.'+key,before,after})
  })
  if (canonical(nodes) !== canonical(expected)) throw Error(t('protocol.jqOnly'))
  return diff
}
