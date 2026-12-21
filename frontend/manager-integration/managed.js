import { endpoint, readBinding, target } from './protocol.js'

export function mount(script) {
  const [edition, workspace, workspaceId, targetId] = script.search.slice(1).split(',')
  const oss = edition === 'oss'
  const base = new URL('../', script).pathname
  const editor = new URL('editor/index.html', script)

  function binding(page) {
    if (page.origin !== script.origin || page.username || page.password) return
    const context = target(page, base, oss)
    if (context?.workspace === workspace) return context
  }

  function destination(instanceId, routeId) {
    const url = new URL(editor)
    url.search = new URLSearchParams({ mode:'managed', workspaceId, targetId, instanceId, routeId })
    return url
  }

  // Store only the Manager path and optional Route, scoped to this tab and exact binding.
  function addReturn(page) {
    const saved = sessionStorage.getItem(page.href)
    if (!saved) return
    const source = new URL(saved, script)
    const context = binding(source)
    const routeId = page.searchParams.get('routeId')
    if (!context || !routeId || source.hash || source.search !== (context.routeId ? '?routeId=' + routeId : '') ||
        destination(context.instanceId, routeId).href !== page.href) return
    const back = document.createElement('a')
    back.textContent = '← 返回 Manager 原實例'
    back.href = source.href
    back.referrerPolicy = 'no-referrer'
    document.querySelector('#boxer header')?.prepend(back)
  }

  function install() {
    let current
    let controller
    const button = document.createElement('button')
    button.type = 'button'
    button.style.cssText = 'position:fixed;right:20px;bottom:24px;z-index:1000;background:#0044f4;color:white;padding:10px 16px;border:0;border-radius:4px;cursor:pointer'
    function reset() {
      controller?.abort()
      button.remove()
      current = undefined
    }
    function sync() {
      if (current === location.href || !window.K_CONFIG) return
      reset()
      current = location.href
      const page = new URL(current)
      const context = binding(page)
      if (!context) return
      controller = new AbortController()
      const { signal } = controller
      const active = () => !signal.aborted && location.href === page.href
      button.disabled = false
      button.textContent = '全頁開啟 Boxer 受管編輯器'
      button.onclick = async () => {
        if (!active()) return
        button.disabled = true
        button.textContent = '正在核對實例…'
        try {
          const api = endpoint(window.K_CONFIG, location, context, oss)
          const { p } = await readBinding(api, context, AbortSignal.any([signal, AbortSignal.timeout(15000)]))
          if (!active()) return
          const url = destination(context.instanceId, p.route.id)
          sessionStorage.setItem(url.href, page.pathname + (context.routeId ? '?routeId=' + context.routeId : ''))
          const link = document.createElement('a')
          link.href = url.href
          link.referrerPolicy = 'no-referrer'
          link.click()
        } catch {
          if (active()) button.textContent = '無法核對實例或開啟編輯器，請重試'
        } finally {
          if (active()) button.disabled = false
        }
      }
      document.body.append(button)
    }
    setInterval(sync, 250)
    window.addEventListener('pagehide', reset)
    sync()
  }

  if (window === window.top && location.origin === script.origin && ['oss','enterprise'].includes(edition) &&
      workspace && workspaceId && targetId) {
    window.addEventListener('pageshow', event => { if (event.persisted) location.reload() })
    if (location.pathname === editor.pathname) addReturn(new URL(location.href))
    else install()
  }
}

if (typeof window !== 'undefined') mount(new URL(import.meta.url))
