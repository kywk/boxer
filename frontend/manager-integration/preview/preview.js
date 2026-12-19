import { accepts, channel } from '../protocol.js'
const instanceId = new URL(location.href).searchParams.get('instanceId')
const notify = type => parent.postMessage({ channel, instanceId, type }, location.origin)
function receive(event) {
  if (!accepts(event, parent, location.origin, instanceId)) return
  const data = event.data
  if (data.type !== 'init' || data.source !== null || data.writable !== false) return
  window.removeEventListener('message', receive)
  document.querySelector('#info').textContent = [
    data.workspace, 'Route ' + data.routeId, '實例 ' + instanceId, '版本 ' + data.version,
    '缺少 YAML 來源，僅供檢視。無法儲存或部署。'
  ].join(' · ')
  document.querySelector('pre').textContent = data.config.plan
  const back = document.querySelector('button')
  back.hidden = false
  back.onclick = () => notify('close')
}
if (window !== parent && instanceId && location.origin !== 'null') {
  window.addEventListener('message', receive)
  notify('ready')
}
