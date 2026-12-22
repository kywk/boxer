import { endpoint, readBinding, target } from './protocol.js'
import { t } from './i18n.js'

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
    url.search = new URLSearchParams({ mode:'managed', from:'manager', workspaceId, targetId, instanceId, routeId })
    return url
  }

  function install() {
    let current
    let controller
    const retry = document.createElement('button')
    retry.type = 'button'
    retry.textContent = t('managed.retry')
    const link = document.createElement('a')
    link.target = '_blank'
    link.rel = 'noopener noreferrer'
    retry.style.cssText = link.style.cssText = 'position:fixed;right:20px;bottom:24px;z-index:1000;background:#0044f4;color:white;padding:10px 16px;border:0;border-radius:4px;cursor:pointer'
    function reset() {
      controller?.abort()
      link.remove()
      retry.remove()
      current = undefined
    }
    async function sync() {
      if (current === location.href || !window.K_CONFIG) return
      reset()
      current = location.href
      const page = new URL(current)
      const context = binding(page)
      if (!context) return
      controller = new AbortController()
      const { signal } = controller
      const active = () => !signal.aborted && location.href === page.href
      try {
        const api = endpoint(window.K_CONFIG, location, context, oss)
        const { p } = await readBinding(api, context, AbortSignal.any([signal, AbortSignal.timeout(15000)]))
        if (!active()) return
        link.href = destination(context.instanceId, p.route.id).href
        link.textContent = t('managed.open')
        link.onclick = event => {
          if (!active()) event.preventDefault()
        }
      } catch {
        if (!active()) return
        document.body.append(retry)
        return
      }
      document.body.append(link)
    }
    function refresh() {
      reset()
      return sync()
    }
    retry.onclick = refresh
    window.addEventListener('focus', refresh)
    setInterval(sync, 250)
    window.addEventListener('pagehide', reset)
    sync()
  }

  if (window === window.top && location.origin === script.origin && ['oss','enterprise'].includes(edition) &&
      workspace && workspaceId && targetId) {
    window.addEventListener('pageshow', event => { if (event.persisted) location.reload() })
    install()
  }
}

if (typeof window !== 'undefined') mount(new URL(import.meta.url))
