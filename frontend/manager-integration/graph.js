// Shared by the standalone Manager host and the bundled editor.
import { t } from './i18n.js'
function requireValid(ok) {
  if (!ok) throw Error(t('graph.mismatch'))
}
const identifier = value => typeof value === 'string' && /^[A-Za-z]\w*$/.test(value)
const record = value => value && typeof value === 'object' && !Array.isArray(value)
const limit = (value, max) => requireValid(value === undefined ||
  (Number.isInteger(value) && value >= 1 && value <= max))
function parameters(path) {
  requireValid(typeof path === 'string' && path.startsWith('/') && path.length <= 2048 && !path.includes('//'))
  const keys = new Set()
  for (const part of path.split('/').filter(Boolean)) {
    if (/^[\w~-]+$/.test(part)) continue
    const key = /^\{([A-Za-z]\w*)\}$/.exec(part)?.[1]
    requireValid(key && !keys.has(key) && keys.size < 32)
    keys.add(key)
  }
  return keys
}

export function checkJq(program) {
  const restricted = /\b(import|include|module|modulemeta|env|input|inputs|input_filename|input_line_number|debug|stderr|halt|halt_error|def|recurse|repeat|until|while)\b/
  requireValid(typeof program === 'string' && program.trim() && new TextEncoder().encode(program).length <= 4096 &&
    !/[\0$#\\]/.test(program) && !restricted.test(program))
}

const fields = {
  call:['service','method','path','timeoutMs','retry'], jq:['jq','outputMode'],
  branch:['jq','then','else'], switch:['jq','cases','else'], merge:['mode','branches','key'],
  response:['status','headers'], service_request:[],
}

export function validateGraph(c, route) {
  const proxy = c.mode === 'proxy'
  const method = c.method ?? 'GET'
  const params = parameters(c.path)
  const pattern = '~' + c.path.replace(/\{\w+\}/g,'[^/]+') + '$'
  requireValid(typeof route.name === 'string' && route.name.trim() && route.strip_path === false &&
    Array.isArray(route.methods) && route.methods.length === 1 && route.methods[0] === method &&
    Array.isArray(route.paths) && route.paths.length === 1 && route.paths[0] === pattern)
  requireValid(Object.keys(c).every(k => ['mode','method','path','services','upstream','nodes','timeoutMs','maxConcurrent','maxCalls'].includes(k)))
  limit(c.timeoutMs,10000)
  limit(c.maxConcurrent,10)
  limit(c.maxCalls,30)
  requireValid(record(c.services) && Object.keys(c.services).length)
  for (const [name,url] of Object.entries(c.services)) {
    requireValid(name.trim() && typeof url === 'string' &&
      /^(?:https:\/\/[a-zA-Z0-9][\w.-]*|http:\/\/127\.0\.0\.1)(?::\d{1,5})?\/?$/.test(url) &&
      new URL(url).port !== '0')
  }
  const bound = key => typeof key === 'string' && Object.hasOwn(c.services,key)
  requireValid(proxy ? bound(c.upstream) && !route.preserve_host && ['GET','POST','PUT','PATCH','DELETE'].includes(c.method)
    : c.mode === 'aggregate' && method === 'GET' && c.upstream === undefined && !route.service)
  requireValid(Array.isArray(c.nodes) && c.nodes.length && c.nodes.length <= 50)
  const index = new Map()
  let response, before
  for (const n of c.nodes) {
    requireValid(identifier(n.id) && !['request','response','service_request','service_response','constructor','prototype'].includes(n.id) &&
      !index.has(n.id) && typeof n.type === 'string' && Object.hasOwn(fields,n.type))
    index.set(n.id,n)
    requireValid(Object.keys(n).every(k => ['id','type','inputs','after',...fields[n.type]].includes(k)))
    const inputs = n.inputs ?? {}
    const keys = Object.keys(inputs)
    requireValid(record(inputs) && keys.length <= 50 && keys.every(identifier))
    requireValid(n.after === undefined || (Array.isArray(n.after) && n.after.length <= 50))
    if (n.type === 'call') {
      const path = parameters(n.path)
      requireValid(bound(n.service) && n.method === 'GET' && path.size === keys.length && keys.every(k => path.has(k)))
      limit(n.timeoutMs,3000)
      if (n.retry !== undefined) {
        const r = n.retry
        requireValid(record(r) && Object.hasOwn(r,'maxAttempts') && r.maxAttempts !== undefined)
        limit(r.maxAttempts,3)
        requireValid(r.backoffMs === undefined ||
          (Number.isInteger(r.backoffMs) && r.backoffMs >= 0 && r.backoffMs <= 10000))
        requireValid(Object.entries(r).every(([key,value]) =>
          ['maxAttempts','backoffMs'].includes(key) ||
          (['exponential','jitter','safe'].includes(key) && typeof value === 'boolean')))
      }
    } else if (n.type === 'jq') {
      checkJq(n.jq)
      requireValid(['single','first','array'].includes(n.outputMode))
    } else if (n.type === 'branch' || n.type === 'switch') {
      checkJq(n.jq)
      requireValid(typeof n.else === 'string')
      if (n.type === 'branch') requireValid(typeof n.then === 'string')
      else requireValid(record(n.cases) && Object.keys(n.cases).length > 0 && Object.keys(n.cases).length <= 50)
    } else if (n.type === 'merge') {
      if (n.mode === 'named') requireValid(keys.length && n.branches === undefined)
      else requireValid(['object','array','byKey'].includes(n.mode) && !keys.length &&
        Array.isArray(n.branches) && n.branches.length && n.branches.length <= 50)
      requireValid(n.mode === 'byKey' ? typeof n.key === 'string' && n.key.length : n.key === undefined)
    } else {
      requireValid(keys.length === 1 && keys[0] === 'body')
      if (n.type === 'service_request') {
        requireValid(proxy && !before)
        before = n
      } else {
        requireValid(!response && ((proxy && (n.status === undefined || n.status === 0)) ||
          (Number.isInteger(n.status) && n.status >= 200 && n.status <= 599)))
        requireValid(n.headers === undefined || (record(n.headers) && Object.entries(n.headers)
          .every(([k,v]) => k === 'Content-Type' && v === 'application/json')))
        response = n
      }
    }
  }
  requireValid(response)
  const visiting = new Set(), done = new Set()
  let calls = proxy ? 1 : 0
  function visit(n, phase) {
    if (done.has(n)) return
    requireValid(!visiting.has(n))
    visiting.add(n)
    function edge(ref, control) {
      requireValid(typeof ref === 'string')
      if (!control && (ref === 'request.body' || (ref.startsWith('request.path.') && params.has(ref.slice(13))) ||
          (proxy && phase !== 'before' && ref === 'service_response.body'))) return
      const dep = index.get(ref.split('.')[0])
      requireValid(dep && ['jq','call','branch','switch','merge'].includes(dep.type) && (ref === dep.id ||
        (!control && dep.type === 'call' && [dep.id+'.body',dep.id+'.status'].includes(ref))))
      visit(dep, phase)
    }
    for (const ref of Object.values(n.inputs ?? {})) edge(ref,false)
    if (n.type === 'branch') edge(n.then,false)
    if (n.type === 'branch' || n.type === 'switch') edge(n.else,false)
    for (const ref of Object.values(n.cases ?? {})) edge(ref,false)
    for (const ref of n.branches ?? []) edge(ref,false)
    for (const ref of n.after ?? []) edge(ref,true)
    if (phase !== 'unused' && n.type === 'call') calls++
    visiting.delete(n)
    done.add(n)
  }
  if (before) visit(before,'before')
  visit(response,'after')
  for (const n of c.nodes) visit(n,'unused')
  requireValid(calls <= (c.maxCalls ?? 30))
}
