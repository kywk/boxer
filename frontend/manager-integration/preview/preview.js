import { accepts, channel } from '../protocol.js'
import { currentLocale, langTag, t } from '../i18n.js'
document.documentElement.lang = langTag(currentLocale())
document.querySelector('h1').textContent = t('preview.title')
document.querySelector('#info').textContent = t('preview.waiting')
document.querySelector('button').textContent = t('preview.back')
const instanceId = new URL(location.href).searchParams.get('instanceId')
const notify = type => parent.postMessage({ channel, instanceId, type }, location.origin)
function receive(event) {
  if (!accepts(event, parent, location.origin, instanceId)) return
  const data = event.data
  if (data.type !== 'init' || data.source !== null || data.writable !== false && !data.route) return
  window.removeEventListener('message', receive)
  document.querySelector('#info').textContent = [
    data.workspace, 'Route ' + data.routeId, t('preview.instance', {id:instanceId}), t('preview.version', {version:data.version}),
    data.route ? t('preview.readOnly', {mode:data.config.mode}) : t('preview.noSource')
  ].join(' · ')
  document.querySelector('pre').textContent = data.config.plan ?? JSON.stringify(data.config,null,2)
  const back = document.querySelector('button')
  back.hidden = false
  back.onclick = () => notify('close')
}
if (window !== parent && instanceId && location.origin !== 'null') {
  window.addEventListener('message', receive)
  notify('ready')
}
