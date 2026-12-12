// 在 frontend 執行 npm run build 後，使用已安裝 Playwright 的測試環境執行 node --test src/managed/operations.test.cjs。
const { test } = require('node:test')
const assert = require('node:assert/strict')
const path = require('node:path')
const { chromium, webkit } = require('playwright')

for (const engine of [chromium, webkit]) test(engine.name() + ' 路由維運與編輯保護', async t => {
  const browser = await engine.launch()
  t.after(() => browser.close())
  const page = await browser.newPage()
  page.setDefaultTimeout(4500)
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  const button = name => page.getByRole('button', { name })
  const trigger = { method: 'GET', host: 'example.test', path: '/orders/{id}' }
  const flow = { name: '訂單', flowId: 'f', activeRevision: 1, disabledRevision: null }
  const job = { deploymentId: 'd', flowId: 'f', operation: 'DISABLE', revision: 1, status: 'UNKNOWN',
    nodes: [{ node: 1, status: 'STALE', httpStatus: 200, planHash: 'old' }] }
  let role = 'Admin'
  let drift = 'MATCH'
  const writes = []
  await page.route('**/*', async route => {
    const request = route.request()
    const url = new URL(request.url())
    if (!url.pathname.startsWith('/api/')) {
      return route.fulfill({ path: path.join(__dirname, '../../dist', url.pathname === '/' ? 'index.html' : url.pathname) })
    }
    const endpoint = url.pathname.slice('/api/v1/workspaces'.length)
    if (request.method() !== 'GET') writes.push([endpoint, request.postDataJSON(), request.headers()['idempotency-key']])
    const responses = {
      '': [{ id: 'w', name: '工作區', role }],
      '/w/flows': [flow],
      '/w/instances/p': { routeId: 'r', pluginId: 'p', ...trigger, flowId: 'f', fingerprint: 'fp', adoptable: true, readOnly: false },
      '/w/adoptions': { flowId: 'f' },
      '/w/services': [],
      '/w/flows/f/draft': { draftVersion: 1, name: flow.name, trigger, steps: [], response: { status: 200, headers: {}, body: {} } },
      '/w/flows/f': { ...flow, bindingStatus: drift !== 'MATCH' ? 'UNKNOWN' : flow.activeRevision ? 'ACTIVE' : 'DISABLED', controlPlaneDrift: drift },
      '/w/flows/f/revisions': [{ revision: 1, planHash: 'old' }],
      '/w/flows/f/disable': { ...job, status: 'QUEUED' },
      '/w/deployments/d': job,
      '/w/deployments/d/reconcile': { ...job, status: 'QUEUED' },
      '/w/flows/f/validate': { revision: 2, planHash: 'next', affectedResources: [trigger] },
      '/w/flows/f/deployments': { ...job, deploymentId: 'new', revision: 2, status: 'QUEUED' },
      '/w/deployments/new': { ...job, deploymentId: 'new', operation: 'PUBLISH', revision: 2, status: 'ACTIVE' },
      '/w/audit-events': [{ ...job, actor: 'operator', cursor: 1 }],
    }
    if (!(endpoint in responses)) errors.push(endpoint)
    if (endpoint === '/w/flows/f/deployments') Object.assign(flow, { activeRevision: 2, disabledRevision: null })
    if (endpoint === '/w/audit-events' && (role !== 'Admin' || url.searchParams.get('flowId') !== 'f')) errors.push('audit')
    await route.fulfill({ json: responses[endpoint] ?? {}, headers: { ETag: '"1"' } })
  })
  await page.goto('https://boxer.test/?workspaceId=w&pluginId=p')
  await button('導入既有實例').click()
  await button('確認接入').click()
  await button(/停用端點/).waitFor()
  assert.deepEqual(writes[0].slice(0, 2), ['/w/adoptions', { flowId: 'f', routeId: 'r', fingerprint: 'fp', confirm: true }])
  const heights = await page.locator('.bar select, .bar button, aside .row:has(select[aria-label="跳至節點"]) > *').evaluateAll(
    els => els.map(el => el.getBoundingClientRect().height))
  assert.deepEqual(heights, [38, 38, 38, 38])
  const name = page.getByLabel('端點名稱')
  await name.fill('未儲存')
  page.once('dialog', d => d.dismiss())
  await button('登出').click()
  assert.equal(await name.inputValue(), '未儲存')
  await name.fill(flow.name)
  page.once('dialog', d => d.dismiss())
  await button(/停用端點/).click()
  assert.equal(writes.length, 1)
  page.once('dialog', d => d.accept())
  await button(/停用端點/).click()
  await page.getByText('DISABLE v1 · UNKNOWN').waitFor()
  assert.deepEqual(writes[1][1], { expectedActiveRevision: 1 })
  assert.ok(writes[1][2])
  assert.ok(await button('驗證與查看差異').isDisabled())
  await page.goto('https://boxer.test/')
  await button(/訂單/).click()
  await page.getByText(/節點 1 · STALE/).waitFor()
  job.status = 'PARTIAL'
  await button('重新查詢進度').click()
  await page.getByText('DISABLE v1 · PARTIAL').waitFor()
  job.status = 'DISABLED'
  Object.assign(flow, { activeRevision: null, disabledRevision: 1 })
  page.once('dialog', d => d.accept())
  await button('重新查證部署').click()
  await button('驗證恢復版本').click()
  await button('確認恢復').click()
  await page.getByText('PUBLISH v2 · ACTIVE').waitFor()
  assert.deepEqual(writes.map(row => row[0]), ['/w/adoptions', '/w/flows/f/disable', '/w/deployments/d/reconcile', '/w/flows/f/validate', '/w/flows/f/deployments'])
  assert.deepEqual(writes.at(-1)[1], { sourceRevision: 1, expectedActiveRevision: null, planHash: 'next' })
  assert.ok(writes.at(-1)[2])
  await button('查詢流程稽核紀錄').click()
  await page.getByText(/operator/).waitFor()
  drift = 'DRIFTED'
  await button('重新檢查漂移').click()
  await page.getByText(/DRIFTED/).waitFor()
  assert.ok(await button(/停用端點/).isDisabled())
  role = 'Viewer'
  drift = 'MATCH'
  await page.reload()
  await button(/訂單/).click()
  await page.getByText(/控制平面漂移 MATCH/).waitFor()
  assert.equal(await button(/停用端點|查詢流程稽核紀錄|驗證與查看差異/).count(), 0)
  assert.deepEqual(errors, [])
})
