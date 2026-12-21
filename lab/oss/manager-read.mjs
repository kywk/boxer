// Kong Manager uses scoped URLs when opened from a Route's Plugins tab.
import assert from 'node:assert/strict'
const api = 'http://127.0.0.1:39102/api'
const authorization = 'Basic '+Buffer.from('boxer:'+process.env.EDITOR_PASSWORD).toString('base64')
const get = (path,method='GET') => fetch(api+path,{method,headers:{authorization},redirect:'error'})
const {data} = await (await get('/plugins')).json()
assert.ok(data.length >= 2)
assert.equal((await get('/schemas/plugins/boxer')).status,200)
for (const plugin of data.sort((a,b)=>a.config.mode.localeCompare(b.config.mode))) {
  const path = '/plugins/'+plugin.id
  const scoped = '/routes/'+plugin.route.id+path
  const direct = await get(path)
  assert.equal(direct.status,200)
  const response = await get(scoped)
  console.log(plugin.config.mode,'GET',path,direct.status,'GET',scoped,response.status)
  assert.equal(response.status,200)
  assert.deepEqual(await response.json(),await direct.json())
  const other = data.find(p=>p.route.id!==plugin.route.id)
  assert.equal((await get('/routes/'+other.route.id+path)).status,404)
  assert.equal((await get(scoped,'PATCH')).status,405)
}
