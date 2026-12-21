// Local acceptance only. Admin listens on loopback in this network namespace.
// Exactly one process owns all writes. Never publish the underlying Admin API.
import { createServer } from 'node:http'
import { createHash, timingSafeEqual } from 'node:crypto'
import { spawn } from 'node:child_process'
import { aggregate, canonical, checkNodes } from '../protocol.js'
import { validateGraph } from '../graph.js'

const host = '127.0.0.1:39102'
const admin = 'http://127.0.0.1:8001'
const gui = 'http://127.0.0.1:8002'
if (!process.env.EDITOR_PASSWORD?.trim()) throw Error('EDITOR_PASSWORD required')
const expected = Buffer.from('Basic ' + Buffer.from('boxer:' + process.env.EDITOR_PASSWORD).toString('base64'))
delete process.env.EDITOR_PASSWORD
const uuid = /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/
const lists = new Set(['/routes','/services','/plugins','/plugins/enabled','/upstreams','/consumers','/certificates','/snis','/ca_certificates','/vaults','/key-sets','/keys'])
const publicLists = new Set(['/routes','/services','/plugins'])
function allowed(path) {
  return ['/','/status','/status/ready','/endpoints','/plugins/enabled'].includes(path) ||
    lists.has(path) ||
    /^\/schemas\/(?:plugins\/[\w-]+|services|routes|plugins)$/.test(path) ||
    /^\/(?:services|routes)\/[\w-]+(?:\/plugins|\/routes)?$/.test(path)
}

function requireThat(ok, status = 400) {
  if (!ok) throw Object.assign(Error(), {status})
}
async function request(url, options = {}) {
  return fetch(url, { redirect:'error', signal:AbortSignal.timeout(5000), ...options })
}
function json(res, data, status = 200) {
  res.writeHead(status, {'Content-Type':'application/json'})
  res.end(JSON.stringify(data))
}

async function snapshot(path) {
  const result = await request(admin + path)
  requireThat(result.ok, result.status)
  const plugin = await result.json()
  requireThat(plugin.id === path.slice('/plugins/'.length) && plugin.name === 'boxer' &&
    uuid.test(plugin.route?.id) && !plugin.service && !plugin.consumer && !plugin.consumer_group, 403)
  const response = await request(admin + '/routes/' + plugin.route.id)
  requireThat(response.ok, 409)
  const route = await response.json()
  requireThat(route.id === plugin.route.id, 409)
  const etag = '"' + createHash('sha256').update(canonical({plugin,route})).digest('hex') + '"'
  let writable = false
  if (plugin.config.mode === 'aggregate') {
    try {
      validateGraph(aggregate(plugin.config), route)
      writable = true
    } catch { /* Unrecognized graphs remain read-only. */ }
  }
  return {plugin,route,etag,writable}
}

function compile(program) {
  return new Promise((resolve, reject) => {
    const proc = spawn('/opt/check-jq', [], {
      env:{LANG:'C'}, timeout:2000, killSignal:'SIGKILL', stdio:['pipe','ignore','ignore'],
    })
    proc.once('error', reject)
    proc.stdin.on('error', reject)
    proc.once('close', code => resolve(code === 0))
    proc.stdin.end(program)
  })
}

let writing = false
let uncertain = false
async function patch(req, res, path) {
  requireThat(req.headers.origin === 'http://' + host, 403)
  requireThat(/^application\/json(?:;\s*charset=utf-8)?$/i.test(req.headers['content-type']), 415)
  requireThat(req.headers['if-match'], 428)
  const chunks = []
  let length = 0
  for await (const chunk of req) {
    length += chunk.length
    requireThat(length <= 262144, 413)
    chunks.push(chunk)
  }
  requireThat(!uncertain, 503)
  requireThat(!writing, 409)
  writing = true
  try {
    const {plugin,route,etag,writable} = await snapshot(path)
    requireThat(writable, 403)
    requireThat(req.headers['if-match'] === etag, 412)
    const config = aggregate(plugin.config)
    const programs = new Map(config.nodes.map(n => [n.id,n.jq]))
    try {
      const body = JSON.parse(Buffer.concat(chunks).toString())
      const diff = checkNodes(body.config.nodes, config.nodes, true)
      config.nodes = body.config.nodes
      validateGraph(config, route)
      requireThat(diff.length && canonical(body) === canonical({config}))
    } catch { requireThat(false, 422) }
    for (const node of config.nodes) {
      if (node.jq && node.jq !== programs.get(node.id)) requireThat(await compile(node.jq), 422)
    }
    // A lost response can leave a write in flight. Fail closed until the
    // operator reconciles Kong state and restarts this single writer.
    uncertain = true
    const response = await request(admin + path, {
      method:'PATCH', headers:{'Content-Type':'application/json'}, body:JSON.stringify({config}),
    })
    uncertain = response.status >= 500
    await response.body?.cancel()
    requireThat(response.ok, response.status)
    res.writeHead(204).end()
  } finally { writing = false }
}

async function handle(req, res) {
  res.setHeader('Cache-Control', 'no-store')
  res.setHeader('X-Frame-Options', 'SAMEORIGIN')
  res.setHeader('X-Content-Type-Options', 'nosniff')
  requireThat(req.headers.host === host, 403)
  const token = Buffer.from(req.headers.authorization || '')
  if (token.length !== expected.length || !timingSafeEqual(token, expected)) {
    res.setHeader('WWW-Authenticate','Basic realm="Boxer local"')
    return json(res,{message:'Login required'},401)
  }
  const raw = req.url.split('?')[0]
  requireThat(/^\/[a-zA-Z0-9_.\/-]*$/.test(raw) && !raw.includes('//') && !raw.split('/').some(p => p === '..' || p === '.'))
  const read = req.method === 'GET' || req.method === 'HEAD'
  if (raw !== '/api' && !raw.startsWith('/api/')) {
    requireThat(read, 405)
    const result = await request(gui + req.url, {headers:{'Accept-Encoding':'identity'}})
    const data = Buffer.from(await result.arrayBuffer())
    const type = raw.endsWith('.wasm') ? 'application/wasm'
      : raw.endsWith('.html') ? 'text/html' : result.headers.get('content-type')
    res.writeHead(result.status, {'Content-Type':type || 'application/octet-stream'})
    return res.end(data)
  }
  const path = raw.slice(4).replace(/\/$/, '') || '/'
  // Kong Manager scopes its configuration card to the originating route.
  const scoped = /^\/routes\/([^/]+)\/plugins\/([^/]+)$/.exec(path)
  if (scoped && uuid.test(scoped[1]) && uuid.test(scoped[2])) {
    requireThat(read, 405)
    const {plugin} = await snapshot('/plugins/' + scoped[2])
    requireThat(plugin.route.id === scoped[1], 404)
    return json(res,plugin)
  }
  if (path.startsWith('/plugins/') && uuid.test(path.slice('/plugins/'.length))) {
    if (req.method === 'PATCH') return patch(req,res,path)
    requireThat(read, 405)
    const {plugin,etag,writable} = await snapshot(path)
    res.setHeader('ETag', etag)
    if (writable) {
      res.setHeader('Boxer-Write','conditional-patch')
      res.setHeader('Boxer-Flow','v1')
    }
    return json(res,plugin)
  }
  requireThat(read,405)
  requireThat(allowed(path),403)
  const url = new URL(admin + path)
  for (const [key,value] of new URL(req.url,gui).searchParams) {
    if (['offset','size','tags','name'].includes(key)) url.searchParams.set(key,value)
  }
  const response = await request(url)
  requireThat(response.ok, response.status)
  const data = await response.json()
  if (path === '/') {
    const {version,node_id,hostname,plugins,configuration:{database,role}} = data
    return json(res,{version,node_id,hostname,plugins,configuration:{database,role}})
  }
  if (lists.has(path) && !publicLists.has(path) && path !== '/plugins/enabled') {
    return json(res, {data:data.data.map(({id}) => ({id})),next:data.next})
  }
  if (path.endsWith('/plugins') && Array.isArray(data.data)) {
    data.data = data.data.filter(p => p.name === 'boxer')
  }
  return json(res,data)
}

createServer((req,res) => {
  handle(req,res).catch(error => {
    if (res.headersSent) return res.destroy()
    json(res,{message:'Request rejected'},error.status || 502)
  })
}).listen(8080,'0.0.0.0')
