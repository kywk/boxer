// Exercise real iframe messaging with a synthetic Manager and Admin API.
import { createServer } from 'node:http'
import { execFile } from 'node:child_process'
import { promisify } from 'node:util'
import { mkdtemp, readFile, rm } from 'node:fs/promises'
import assert from 'node:assert/strict'
import { fileURLToPath } from 'node:url'
const id = 'a04296b1-b548-4854-8550-30c3317c3f07'
const path = '/default/plugins/boxer/' + id + '/update'
const files = new Map(['host.js','graph.js','protocol.js','i18n.js','preview/index.html','preview/preview.js'].map(file =>
  ['/bundle/'+file.replace('preview/','editor/'),new URL(file,import.meta.url)]))
let reads = 0
const server = createServer(async (req,res) => {
  const url = req.url.split('?')[0]
  if (req.method !== 'GET') return res.writeHead(405).end()
  if (files.has(url)) {
    res.setHeader('Content-Type',url.endsWith('.js')?'application/javascript':'text/html')
    return res.end(await readFile(files.get(url)))
  }
  if (url === '/default/plugins/'+id) {
    res.setHeader('Content-Type','application/json')
    return res.end(JSON.stringify({name:'boxer',id,updated_at:Math.min(++reads,2),
      route:{id:'d04296b1-b548-4854-8550-30c3317c3f07'},
      config:{plan:'{"planVersion":1,"flowId":"hello","revision":1,"steps":[],"response":{"status":200,"body":{"ok":true}}}',
        plan_hash:'0358f6cd96e5bb81b91b5e7149102cd951634d119e7db1b8da909264f178bec3'}}))
  }
  if (url !== path) return res.writeHead(404).end()
  res.setHeader('Content-Type','text/html')
  res.end(`<!doctype html><meta charset=utf-8><body><script>
  localStorage.setItem('boxer:locale','zh-TW')
  window.K_CONFIG={ADMIN_API_URL:location.origin}
  let step=0
  setInterval(()=>{
    const open=document.querySelector('aside button')
    if(!open || open.disabled)return
    if(step===0){step++;open.click();return}
    if(step===1 && !document.querySelector('dialog') && document.body.innerText.includes('版本或綁定已變更')){
      step++;open.click();return
    }
    const frame=document.querySelector('iframe')?.contentDocument
    if(step===2 && frame?.querySelector('pre')?.innerText.includes('hello')){
      step++;frame.querySelector('button').click();return
    }
    if(step===3 && !document.querySelector('dialog') && document.activeElement===open){
      step++;document.title='PASS'
    }
  },50)
  </script><script type="module" src="/bundle/host.js"></script>`)
})
const profile = await mkdtemp(fileURLToPath(new URL('.chrome-',import.meta.url)))
try {
  await new Promise((resolve,reject)=>server.once('error',reject).listen(0,'127.0.0.1',resolve))
  const {stdout} = await promisify(execFile)(process.env.CHROME || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    ['--headless','--no-first-run','--disable-background-networking','--disable-sync','--user-data-dir='+profile,
     '--dump-dom','--virtual-time-budget=4000','http://127.0.0.1:'+server.address().port+path],{timeout:20000})
  assert.match(stdout,/<title>PASS<\/title>/)
  console.log('PASS version conflict, fullscreen, init, close, focus, GET count',reads)
} finally {
  server.close()
  await rm(profile,{recursive:true,force:true,maxRetries:3})
}
