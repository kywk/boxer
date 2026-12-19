import { accepts, channel, endpoint, read, target } from './protocol.js'

const assets = new URL('.', import.meta.url)
const base = new URL('../', assets).pathname
let current
let dispose
function sync() {
  if (current === location.href) return
  dispose?.()
  current = location.href
  const context = target(new URL(current), base)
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
  open.style.cssText = 'margin-top:8px;background:#075985;color:white;padding:8px 16px;border-radius:6px;cursor:pointer'
  panel.append(status, open)
  document.body.append(panel)
  let dialog
  let baseline
  function close() {
    dialog?.close()
    dialog?.remove()
    dialog = null
    open.focus()
  }
  dispose = () => { abort.abort(); close(); panel.remove() }

  async function refresh(expand) {
    open.disabled = true
    status.textContent = 'Boxer · 正在核對實例…'
    try {
      const api = endpoint(window.K_CONFIG, location, context)
      const snapshot = await read(api, context, AbortSignal.any([abort.signal, AbortSignal.timeout(10000)]))
      if (!active()) return
      const changed = baseline && (snapshot.version !== baseline.version || snapshot.routeId !== baseline.routeId)
      baseline = snapshot
      status.textContent = (changed ? '線上版本或綁定已變更，請重新確認。' : '') +
        'Boxer · ' + snapshot.workspace + ' · Route ' + snapshot.routeId +
        ' · ' + snapshot.config.plan_hash.slice(0, 12) + ' · 缺少 YAML 來源，僅供檢視' +
        (window.K_CONFIG.RBAC === 'off' ? '（Manager 未啟用 RBAC）' : '')
      if (expand && !changed) show(snapshot)
    } catch (error) {
      if (!active()) return
      baseline = null
      status.textContent = 'Boxer · ' + (error.constructor === Error ? error.message : '無法驗證設定或連線，請確認登入狀態與 API')
    } finally {
      open.disabled = false
      open.textContent = baseline ? '全螢幕開啟 Editor' : '重新讀取'
    }
  }

  function show(snapshot) {
    const modal = document.createElement('dialog')
    dialog = modal
    modal.style.cssText = 'margin:0;border:0;padding:0;width:100%;height:100%;max-width:none;max-height:none;display:flex;flex-direction:column'
    const back = document.createElement('button')
    back.textContent = '← 返回原實例'
    back.style.cssText = 'padding:12px;cursor:pointer;align-self:start'
    back.onclick = close
    modal.oncancel = event => { event.preventDefault(); close() }
    const frame = document.createElement('iframe')
    frame.title = 'Boxer Editor'
    frame.style.cssText = 'flex:1;border:0;width:100%'
    const url = new URL('editor/index.html', assets)
    url.searchParams.set('instanceId', context.instanceId)
    frame.src = url.href
    let sent = false
    function receive(event) {
      if (!active() || modal !== dialog || !accepts(event, frame.contentWindow, location.origin, context.instanceId)) return
      if (event.data.type === 'close') close()
      if (event.data.type === 'ready' && !sent) {
        sent = true
        frame.contentWindow.postMessage({ channel, type: 'init', ...snapshot }, location.origin)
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
