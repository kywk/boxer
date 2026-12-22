// Shared locale rules for the Manager host scripts and the bundled editor.
// Copied as-is into the Manager GUI, so it stays dependency-free.
export const storageKey = 'boxer:locale'
export const locales = ['en', 'zh-TW', 'zh-CN']

/** Maps BCP 47 tags in preference order to a supported locale. Unknown tags fall back to English. */
export function resolveLocale(tags) {
  for (const raw of tags) {
    const tag = typeof raw === 'string' ? raw.trim().toLowerCase() : ''
    if (!tag) continue
    if (tag === 'en' || tag.startsWith('en-')) return 'en'
    if (tag === 'zh' || tag.startsWith('zh-')) {
      if (/^zh-hans\b/.test(tag)) return 'zh-CN'
      return /^zh-(hant|tw|hk|mo)\b/.test(tag) ? 'zh-TW' : 'zh-CN'
    }
  }
  return 'en'
}

let pinned
/** The bundled editor pins its own reactive choice. Pass undefined to follow storage and the browser again. */
export function pinLocale(locale) {
  pinned = locales.includes(locale) ? locale : undefined
}

// Read on every call: the editor tab shares this origin and may change the stored choice.
export function currentLocale() {
  if (pinned) return pinned
  let saved = null
  try { saved = globalThis.localStorage?.getItem(storageKey) } catch { /* Storage may be blocked. */ }
  return resolveLocale([saved, ...(globalThis.navigator?.languages ?? [])])
}

export const messages = {
  en: {
    'host.checking': 'Boxer · Verifying the instance…',
    'host.changed': 'The live version or binding changed. Confirm again. ',
    'host.writable': 'Preview and save',
    'host.exportOnly': 'Export only',
    'host.noSource': 'No YAML source. View only.',
    'host.rbacOff': ' (Manager RBAC is off)',
    'host.verifyFailed': 'Cannot verify the configuration or connection. Check your sign-in and the API.',
    'host.openEditor': 'Open Editor full screen',
    'host.reload': 'Reload',
    'host.back': '← Back to instance',
    'host.authChanged': 'Manager authorization or the draft changed. Reopen the editor.',
    'host.confirmSave': 'Update the node settings of Boxer instance {id}?\n{diff}',
    'host.saved': 'Boxer · Re-read and verified {id}',
    'host.saveUnknown': 'Cannot confirm the save result. Go back and reload.',
    'managed.retry': 'Cannot verify the instance. Click to retry.',
    'managed.open': 'Open the Boxer managed editor in a full page',
    'protocol.adminApi': 'Unsupported Admin API address',
    'protocol.denied': 'Not signed in, or no permission to read this instance',
    'protocol.readFailed': 'Failed to read the instance ({status})',
    'protocol.badInstance': 'The instance, binding, or configuration format does not match',
    'protocol.routeRead': 'Cannot verify the Route, or no permission to read it',
    'protocol.routeMismatch': 'The Route binding does not match',
    'protocol.planFormat': 'The execution plan format does not match',
    'protocol.planHash': 'The execution plan version or hash does not match',
    'protocol.https': 'Verifying the configuration requires HTTPS or localhost',
    'protocol.exportOnly': 'This instance is export-only',
    'protocol.conflict': 'Version conflict. Go back and reopen.',
    'protocol.noDiff': 'No differences',
    'protocol.authChanged': 'The authorization or instance changed',
    'protocol.noSavePermission': 'No permission to save',
    'protocol.rejected': 'The API rejected the save. Export the draft. ({status})',
    'protocol.rereadMismatch': 'The re-read after saving does not match. Go back and check. Do not resend.',
    'protocol.flowOnly': 'Only flow control, data mappings, jq, and response status codes can be written back',
    'protocol.nodeCount': 'The number of nodes changed',
    'protocol.status': 'Check the status code',
    'protocol.jqOnly': 'Only existing jq and response status codes can be written back',
    'graph.mismatch': 'Cannot verify the Kong graph or Route',
    'preview.title': 'Boxer Editor · Execution plan',
    'preview.waiting': 'Waiting for Manager to verify the instance. This page cannot load on its own.',
    'preview.back': 'Back to instance',
    'preview.instance': 'Instance {id}',
    'preview.version': 'Version {version}',
    'preview.readOnly': '{mode} configuration, read-only preview',
    'preview.noSource': 'No YAML source. View only. Cannot save or deploy.',
  },
  'zh-TW': {
    'host.checking': 'Boxer · 正在核對實例…',
    'host.changed': '線上版本或綁定已變更，請重新確認。',
    'host.writable': '可預覽儲存',
    'host.exportOnly': '僅可匯出',
    'host.noSource': '缺少 YAML 來源，僅供檢視',
    'host.rbacOff': '（Manager 未啟用 RBAC）',
    'host.verifyFailed': '無法驗證設定或連線，請確認登入狀態與 API',
    'host.openEditor': '全螢幕開啟 Editor',
    'host.reload': '重新讀取',
    'host.back': '← 返回原實例',
    'host.authChanged': 'Manager 授權或草稿已變更，請重新開啟',
    'host.confirmSave': '確認更新 Boxer 實例 {id} 的節點設定？\n{diff}',
    'host.saved': 'Boxer · 已重讀核對 {id}',
    'host.saveUnknown': '無法確認儲存結果，請返回重讀',
    'managed.retry': '無法核對實例，按此重試',
    'managed.open': '全頁開啟 Boxer 受管編輯器',
    'protocol.adminApi': '不支援此 Admin API 位址',
    'protocol.denied': '未登入或沒有讀取此實例的權限',
    'protocol.readFailed': '讀取實例失敗 ({status})',
    'protocol.badInstance': '實例、綁定或設定格式不符',
    'protocol.routeRead': '無法核對 Route 或沒有讀取權限',
    'protocol.routeMismatch': 'Route 綁定不符',
    'protocol.planFormat': '執行計畫格式不符',
    'protocol.planHash': '執行計畫版本或雜湊不符',
    'protocol.https': '驗證設定需要 HTTPS 或 localhost',
    'protocol.exportOnly': '此實例僅供匯出',
    'protocol.conflict': '版本衝突，請返回並重新開啟',
    'protocol.noDiff': '沒有差異',
    'protocol.authChanged': '授權或實例已變更',
    'protocol.noSavePermission': '沒有儲存權限',
    'protocol.rejected': 'API 拒絕儲存，請匯出草稿 ({status})',
    'protocol.rereadMismatch': '儲存後重讀不符，請返回核對，勿重送',
    'protocol.flowOnly': '僅能回寫流程控制、資料對應、jq 與回應狀態碼',
    'protocol.nodeCount': '節點數量已變更',
    'protocol.status': '請核對狀態碼',
    'protocol.jqOnly': '僅能回寫既有 jq 與回應狀態碼',
    'graph.mismatch': '無法核對 Kong 圖或 Route',
    'preview.title': 'Boxer Editor · 執行計畫',
    'preview.waiting': '等待 Manager 核對實例。無法獨立載入。',
    'preview.back': '返回實例',
    'preview.instance': '實例 {id}',
    'preview.version': '版本 {version}',
    'preview.readOnly': '{mode} 設定唯讀預覽',
    'preview.noSource': '缺少 YAML 來源，僅供檢視。無法儲存或部署。',
  },
  'zh-CN': {
    'host.checking': 'Boxer · 正在核对实例…',
    'host.changed': '线上版本或绑定已更改，请重新确认。',
    'host.writable': '可预览保存',
    'host.exportOnly': '仅可导出',
    'host.noSource': '缺少 YAML 来源，仅供查看',
    'host.rbacOff': '（Manager 未启用 RBAC）',
    'host.verifyFailed': '无法验证配置或连接，请确认登录状态与 API',
    'host.openEditor': '全屏打开 Editor',
    'host.reload': '重新读取',
    'host.back': '← 返回原实例',
    'host.authChanged': 'Manager 授权或草稿已更改，请重新打开',
    'host.confirmSave': '确认更新 Boxer 实例 {id} 的节点配置？\n{diff}',
    'host.saved': 'Boxer · 已重新读取核对 {id}',
    'host.saveUnknown': '无法确认保存结果，请返回重新读取',
    'managed.retry': '无法核对实例，点击重试',
    'managed.open': '整页打开 Boxer 托管编辑器',
    'protocol.adminApi': '不支持此 Admin API 地址',
    'protocol.denied': '未登录或没有读取此实例的权限',
    'protocol.readFailed': '读取实例失败 ({status})',
    'protocol.badInstance': '实例、绑定或配置格式不符',
    'protocol.routeRead': '无法核对 Route 或没有读取权限',
    'protocol.routeMismatch': 'Route 绑定不符',
    'protocol.planFormat': '执行计划格式不符',
    'protocol.planHash': '执行计划版本或哈希不符',
    'protocol.https': '验证配置需要 HTTPS 或 localhost',
    'protocol.exportOnly': '此实例仅供导出',
    'protocol.conflict': '版本冲突，请返回并重新打开',
    'protocol.noDiff': '没有差异',
    'protocol.authChanged': '授权或实例已更改',
    'protocol.noSavePermission': '没有保存权限',
    'protocol.rejected': 'API 拒绝保存，请导出草稿 ({status})',
    'protocol.rereadMismatch': '保存后重新读取不符，请返回核对，勿重新发送',
    'protocol.flowOnly': '仅能回写流程控制、数据映射、jq 与响应状态码',
    'protocol.nodeCount': '节点数量已更改',
    'protocol.status': '请核对状态码',
    'protocol.jqOnly': '仅能回写既有 jq 与响应状态码',
    'graph.mismatch': '无法核对 Kong 图或 Route',
    'preview.title': 'Boxer Editor · 执行计划',
    'preview.waiting': '等待 Manager 核对实例。无法独立加载。',
    'preview.back': '返回实例',
    'preview.instance': '实例 {id}',
    'preview.version': '版本 {version}',
    'preview.readOnly': '{mode} 配置只读预览',
    'preview.noSource': '缺少 YAML 来源，仅供查看。无法保存或部署。',
  },
}

export function t(key, params = {}) {
  const text = messages[currentLocale()][key] ?? messages.en[key] ?? key
  return text.replace(/\{(\w+)\}/g, (match, name) => Object.hasOwn(params, name) ? String(params[name]) : match)
}

/** BCP 47 value for <html lang>. */
export const langTag = locale => ({ en: 'en', 'zh-TW': 'zh-Hant-TW', 'zh-CN': 'zh-Hans-CN' })[locale]
