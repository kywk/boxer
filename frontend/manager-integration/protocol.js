export const channel = 'boxer.manager.v1'
const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/

export function accepts(event, peer, origin, instanceId) {
  const data = event.data
  return !!peer && event.source === peer && origin !== 'null' && event.origin === origin &&
    data?.channel === channel && uuid.test(instanceId) && data.instanceId === instanceId
}

export function target(url, base) {
  if (!url.pathname.startsWith(base)) return
  const parts = url.pathname.slice(base.length).replace(/\/$/, '').split('/')
  if (parts.at(-1) === 'update') parts.pop()
  if (parts.length === 3) parts.unshift('default')
  const [workspace, plugins, name, instanceId] = parts
  if (parts.length !== 4 || plugins !== 'plugins' || name !== 'boxer' ||
      !/^[\w-]+$/.test(workspace) || !uuid.test(instanceId)) return
  const routes = url.searchParams.getAll('routeId')
  if (routes.length > 1 || (routes.length && !uuid.test(routes[0])) ||
      ['consumerId','consumerGroupId','serviceId'].some(key => url.searchParams.has(key))) return
  return { workspace, instanceId, routeId: routes[0] }
}

export function endpoint(k, location, context) {
  const port = location.protocol === 'https:' ? k.ADMIN_API_SSL_PORT : k.ADMIN_API_PORT
  const address = k.ADMIN_API_URL || location.hostname + ':' + port
  const api = new URL(/^https?:\/\//.test(address) ? address : location.protocol + '//' + address)
  if (api.protocol !== location.protocol || api.username || api.password || api.search || api.hash)
    throw Error('不支援此 Admin API 位址')
  api.pathname = api.pathname.replace(/\/$/, '') + '/' + context.workspace + '/plugins/' + context.instanceId
  return api
}

export async function read(api, context, signal) {
  const res = await fetch(api, { credentials: 'include', redirect: 'error', cache: 'no-store', signal })
  if (res.status === 401 || res.status === 403) throw Error('未登入或沒有讀取此實例的權限')
  if (res.status !== 200) throw Error('讀取實例失敗' + ' (' + res.status + ')')
  const p = await res.json()
  const { plan, plan_hash } = p.config || {}
  if (p.name !== 'boxer' || p.id !== context.instanceId || !uuid.test(p.route?.id) ||
      (context.routeId && p.route.id !== context.routeId) || p.service || p.consumer || p.consumer_group ||
      typeof plan !== 'string' || typeof plan_hash !== 'string' || !/^[a-f0-9]{64}$/.test(plan_hash) ||
      !Number.isSafeInteger(p.updated_at)) throw Error('實例、綁定或設定格式不符')
  if (!globalThis.crypto?.subtle) throw Error('驗證設定需要 HTTPS 或 localhost')
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(plan))
  const hash = Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2, '0')).join('')
  if (hash !== plan_hash || JSON.parse(plan)?.planVersion !== 1) throw Error('執行計畫版本或雜湊不符')
  return { ...context, routeId: p.route.id, version: p.updated_at + '/' + hash,
    config: { plan, plan_hash }, source: null, writable: false }
}
