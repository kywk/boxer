import { aggregate, checkNodes, accepts, channel, endpoint, read, save, target } from './protocol.js'
import { t } from './i18n.js'

const assets = new URL('.', import.meta.url)
const oss = new URL(import.meta.url).search === '?oss'
const base = new URL('../', assets).pathname
let current
let dispose
function sync() {
  if (current === location.href) return
  dispose?.()
  current = location.href
  const context = target(new URL(current), base, oss)
  if (!context || window !== top || !window.K_CONFIG) return
  const href = current
  const abort = new AbortController()
  const active = () => !abort.signal.aborted && location.href === href
  const panel = document.createElement('aside')
  panel.style.cssText = 'position:fixed;right:20px;bottom:24px;z-index:1000;background:#fff;color:#142c48;padding:14px;border:1px solid #bfcddd;border-radius:8px;max-width:min(420px,90vw);box-shadow:0 4px 18px #10274322'
  const status = document.createElement('div')
  status.role = 'status'
  const open = document.createElement('button')
  open.type = 'button'
  open.style.cssText = 'margin-top:8px;background:#0044f4;color:white;padding:8px 16px;border:0;border-radius:4px;cursor:pointer'
  panel.append(status, open)
  document.body.append(panel)
  let dialog
  let baseline
  let draft
  let saving = false
  const api = () => endpoint(window.K_CONFIG, location, context, oss)
  // The OSS lab only trusts its authenticated same-origin writer.
  const authorized = () => oss
    ? window.K_CONFIG.ADMIN_API_URL === location.origin + '/api'
    : window.K_CONFIG.RBAC === 'on'
  const timeout = () => AbortSignal.any([abort.signal, AbortSignal.timeout(15000)])
  function close() {
    if (saving && active()) return
    dialog?.close()
    dialog?.remove()
    dialog = null
    open.focus()
  }
  dispose = () => { abort.abort(); close(); panel.remove() }

  async function refresh(expand) {
    open.disabled = true
    status.textContent = t('host.checking')
    try {
      const snapshot = await read(api(), context, timeout(), authorized())
      if (!active()) return
      const changed = baseline && (snapshot.version !== baseline.version || snapshot.routeId !== baseline.routeId)
      baseline = snapshot
      status.textContent = (changed ? t('host.changed') : '') +
        'Boxer · ' + snapshot.workspace + ' · Route ' + snapshot.routeId +
        ' · ' + (snapshot.route ? snapshot.config.mode + ' · ' + (snapshot.writable ? t('host.writable') : t('host.exportOnly')) :
          snapshot.config.plan_hash.slice(0, 12) + ' · ' + t('host.noSource')) +
        (window.K_CONFIG.RBAC === 'off' ? t('host.rbacOff') : '')
      if (expand && !changed) show(snapshot)
    } catch (error) {
      if (!active()) return
      baseline = null
      status.textContent = 'Boxer · ' + (error.constructor === Error ? error.message : t('host.verifyFailed'))
    } finally {
      open.disabled = false
      open.textContent = baseline ? t('host.openEditor') : t('host.reload')
    }
  }

  function show(snapshot) {
    const modal = document.createElement('dialog')
    dialog = modal
    modal.style.cssText = 'margin:0;border:0;padding:0;width:100%;height:100%;max-width:none;max-height:none;display:flex;flex-direction:column'
    const back = document.createElement('button')
    back.textContent = t('host.back')
    back.style.cssText = 'padding:12px;cursor:pointer;align-self:start'
    back.onclick = close
    modal.oncancel = event => { event.preventDefault(); close() }
    const frame = document.createElement('iframe')
    frame.title = 'Boxer Editor'
    frame.style.cssText = 'flex:1;min-height:0;border:0;width:100%'
    const url = new URL('editor/index.html', assets)
    url.searchParams.set('instanceId', context.instanceId)
    frame.src = url.href
    let sent = false
    function send(type, extra = {}) {
      const {workspace, instanceId, routeId, version, config, route, writable} = snapshot
      frame.contentWindow.postMessage({channel, type, workspace, instanceId, routeId, version,
        config, route, writable, flowEditing:snapshot.flowEditing, source:null, ...extra}, location.origin)
    }
    async function receive(event) {
      if (!active() || modal !== dialog || !accepts(event, frame.contentWindow, location.origin, context.instanceId)) return
      if (event.data.type === 'close') close()
      if (event.data.type === 'ready' && !sent) {
        // Keep a way out if the frame fails to load. Once ready it owns navigation.
        back.hidden = true
        sent = true
        send('init', {draft:draft?.version === snapshot.version ? draft.text : undefined})
        return
      }
      const data = event.data
      if (!sent || saving || !snapshot.route || data.version !== snapshot.version) return
      if (data.type === 'draft' && typeof data.text === 'string') draft = {version:data.version, text:data.text}
      if (data.type !== 'save' || !snapshot.writable) return
      if (!authorized() || typeof data.text !== 'string' || draft?.version !== snapshot.version || draft.text !== data.text) {
        send('failed', {message:t('host.authChanged')})
        return
      }
      saving = back.disabled = true
      try {
        const diff = checkNodes(data.nodes, aggregate(snapshot.config).nodes, snapshot.flowEditing)
        if (!diff.length || !window.confirm(t('host.confirmSave', {id:snapshot.instanceId, diff:JSON.stringify(diff,null,2)}))) {
          send('cancel')
          return
        }
        const url = api()
        snapshot = await save(url, snapshot, data.nodes, timeout(),
          () => active() && modal === dialog && authorized() && api().href === url.href)
        baseline = snapshot
        draft = {version:snapshot.version, text:data.text}
        if (active()) {
          status.textContent = t('host.saved', {id:snapshot.instanceId})
          send('saved', {draft:data.text})
        }
      } catch (error) {
        if (active()) send('failed', {message:error.constructor === Error ? error.message : t('host.saveUnknown')})
      } finally {
        saving = back.disabled = false
      }
    }
    window.addEventListener('message', receive)
    modal.onclose = () => window.removeEventListener('message', receive)
    modal.append(back, frame)
    document.body.append(modal)
    modal.showModal()
  }
  open.onclick = () => refresh(!!baseline)
  refresh(false)
}

// Manager uses history.pushState. Leave its router untouched.
setInterval(sync, 250)
window.addEventListener('pagehide', () => { dispose?.(); current = undefined })
sync()
