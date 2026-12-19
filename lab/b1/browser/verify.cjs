const assert = require('node:assert/strict')
const { once } = require('node:events')
const { existsSync, mkdtempSync, readFileSync, readdirSync } = require('node:fs')
const { createServer } = require('node:http')
const path = require('node:path')
const { chromium } = require('playwright-core')

const screenshots = mkdtempSync(path.join(require('node:os').tmpdir(), 'boxer-b4-'))
console.log('截圖目錄', screenshots)
const root = path.resolve(__dirname, '../../..')
const frontend = path.join(root, 'frontend/b1')
const dist = path.join(frontend, 'dist')
const { parse } = require(require.resolve('yaml', { paths: [frontend] }))
const chrome = process.env.CHROME_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
const button = (view, name) => view.getByRole('button', { name, exact: true })
const yaml = view => view.getByRole('textbox', { name: 'YAML 原始碼' })
const lab = page => page.locator('dialog.lab[open]')
const template = parse(readFileSync(path.join(root, 'lab/b2/gateway/kong.yaml'), 'utf8')).routes[0]
const { plugins, ...routeTemplate } = template

// Two synthetic Kong instances. The real host.js reads these fixtures over HTTP.
const instances = ['a', 'b'].map(letter => {
  const id = `${letter}04296b1-b548-4854-8550-30c3317c3f07`
  const route = { ...routeTemplate, id: `${letter}14296b1-b548-4854-8550-30c3317c3f07`, name: `customer-overview-${letter}` }
  const plugin = { id, name: 'boxer', route: { id: route.id }, updated_at: 1, config: plugins[0].config }
  return { route, plugin, page: `/sales/plugins/boxer/${id}/update` }
})

const requests = []
function fixtureServer() {
  const files = new Map()
  const types = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.wasm': 'application/wasm' }
  const asset = (url, file) => files.set(url, { type: types[path.extname(file)], body: readFileSync(file) })
  asset('/index.html', path.join(dist, 'index.html'))
  files.set('/', files.get('/index.html'))
  for (const folder of ['assets', 'engine']) {
    const directory = path.join(dist, folder)
    if (!existsSync(directory)) continue
    for (const file of readdirSync(directory)) {
      if (types[path.extname(file)]) asset(`/${folder}/${file}`, path.join(directory, file))
    }
  }
  for (const [url, file] of [...files]) files.set('/bundle/editor' + url, file)
  for (const file of ['host.js', 'protocol.js', 'graph.js']) asset('/bundle/' + file, path.join(root, 'frontend/manager-integration', file))
  for (const instance of instances) {
    files.set(instance.page, {
      type: types['.html'],
      body: '<!doctype html><meta charset="utf-8"><title>合成 Manager</title><script>window.K_CONFIG={ADMIN_API_URL:location.origin,RBAC:"off"}</script><script type="module" src="/bundle/host.js"></script>',
    })
    for (const [url, data] of [[`/sales/plugins/${instance.plugin.id}`, instance.plugin], [`/sales/routes/${instance.route.id}`, instance.route]]) {
      files.set(url, { type: 'application/json', body: JSON.stringify(data) })
    }
  }
  return createServer((req, res) => {
    const url = new URL(req.url, 'http://127.0.0.1').pathname
    const file = files.get(url)
    const status = req.method !== 'GET' ? 405 : url === '/favicon.ico' ? 204 : file ? 200 : 404
    requests.push({ method: req.method, url, status })
    res.writeHead(status, { 'Content-Type': file?.type || 'text/plain', 'Cache-Control': 'no-store' })
    res.end(status === 200 ? file.body : undefined)
  })
}

function wasmLoads(rows) {
  return rows.filter(row => row.url.endsWith('/engine/boxer.wasm') && row.status === 200).length
}

function engineOnly(start, expected) {
  const rows = requests.slice(start)
  assert.equal(wasmLoads(rows), expected, 'WASM 載入次數')
  assert.ok(rows.every(row => /\/engine\/(boxer\.wasm|worker\.js)$/.test(row.url)), '離線操作出現非引擎請求')
}

async function completed(dialog) {
  const result = dialog.locator('section[aria-live]')
  await result.locator('small').filter({ hasText: /\d+ ms · 格式化輸出 \d+ B/ }).waitFor({ timeout: 15000 })
  return result
}

async function verifySuite(page) {
  const start = requests.length
  const directory = process.argv[3]
  if (directory) {
    const source = file => readFileSync(path.join(directory, file), 'utf8')
    await button(page, 'Split').click()
    await yaml(page).fill(source('composition.yaml'))
    await button(page, '環境與測資').click()
    for (const file of ['environment.yaml', 'tests.yaml']) {
      await lab(page).getByLabel(file).fill(source(file))
    }
    await button(lab(page), 'Run TestSuite').click()
  } else {
    await button(page, '▶ Run TestSuite').click()
  }
  assert.equal(await lab(page).getByLabel('案例').inputValue(), 'active-only')
  const result = await completed(lab(page))
  await page.screenshot({ path: path.join(screenshots, 'boxer-b4.png'), fullPage: true })
  const errors = await result.getByRole('alert').allTextContents()
  if (directory) {
    const output = await result.locator('pre:not([role="alert"])').allTextContents()
    console.log('C001_RESULT', JSON.stringify({ response: output.length ? JSON.parse(output[0]) : null, errors }))
  }
  assert.deepEqual(errors, [])
  const reply = JSON.parse(await result.locator('pre').innerText())
  assert.deepEqual(reply, {
    status: 200, headers: { 'Content-Type': 'application/json' },
    body: { id: 'C001', name: 'Alice', activePolicies: ['P001'] },
  })
  const verification = await result.locator('.good').innerText()
  assert.deepEqual(JSON.parse(verification.replace(/^整套驗證通過\s*/, '')), { passed: 1 })
  engineOnly(start, 2)
  console.log('  active-only', JSON.stringify(reply), verification.replace(/\s+/g, ' '), await result.locator('small').innerText())
}

async function verifyJq(page) {
  await button(page.getByRole('navigation'), 'jq Playground').click()
  const dialog = lab(page)
  const input = JSON.parse(await dialog.getByLabel('輸入 · JSON 物件').inputValue())
  assert.equal(input.customer.name, 'Alice')
  assert.equal(input.policies.items.length, 2)
  const filter = dialog.getByLabel('jq 篩選式')
  const start = requests.length
  await filter.fill('.customer.name | ascii_upcase')
  await button(dialog, '執行 jq').click()
  const result = await completed(dialog)
  assert.deepEqual(await result.getByRole('alert').allTextContents(), [])
  assert.equal(JSON.parse(await result.locator('pre').innerText()), 'ALICE')
  await filter.fill('[')
  await button(dialog, '執行 jq').click()
  await completed(dialog)
  const error = await result.getByRole('alert').innerText()
  assert.match(error, /jq|syntax|compile|parse/i)
  assert.equal(await result.locator('pre').count(), 1)
  engineOnly(start, 2)
  console.log('  jq → "ALICE"；錯誤篩選式 →', error)
}

async function verifyYaml(page) {
  await button(page, 'Split').click()
  const initial = await yaml(page).inputValue()
  const nodes = page.locator('.diagram .node .title')
  const titles = await nodes.allTextContents()
  const edges = await page.locator('.diagram svg path').count()
  await button(page, '插入錯誤').click()
  const invalid = initial + '\nbroken: ['
  assert.equal(await yaml(page).inputValue(), invalid)
  const issue = page.getByRole('button', { name: /未同步 · 第 \d+ 行，第 \d+ 欄/ })
  await issue.waitFor()
  assert.ok(await button(page, '▶ Run TestSuite').isDisabled())
  assert.ok(await button(page, '清除輸入對應').isDisabled())
  assert.deepEqual(await nodes.allTextContents(), titles)
  assert.equal(await page.locator('.diagram svg path').count(), edges)
  await issue.click()
  const caret = await yaml(page).evaluate(el => ({ focused: el === document.activeElement, offset: el.selectionStart }))
  assert.ok(caret.focused && caret.offset >= initial.length)
  console.log('  診斷', await issue.innerText(), '游標', caret.offset, '保留節點／連線', titles.length, edges)

  // Check the other entry to the TestSuite dialog while the document is invalid.
  let bypass
  if (await button(page, '環境與測資').isEnabled()) {
    await button(page, '環境與測資').click()
    const dialog = lab(page)
    if (await button(dialog, 'Run TestSuite').isEnabled()) {
      const start = requests.length
      await button(dialog, 'Run TestSuite').click()
      const result = await completed(dialog)
      bypass = `環境與測資仍可執行；WASM ${wasmLoads(requests.slice(start))} 次；${(await result.getByRole('alert').allTextContents()).join(' ')}`
      await page.screenshot({ path: path.join(screenshots, 'boxer-b4-yaml-bypass.png'), fullPage: true })
    }
    await button(dialog, '關閉').click()
  }
  await button(page, '還原有效版').click()
  assert.equal(await yaml(page).inputValue(), initial)
  await page.getByText('✓ 對應完整', { exact: true }).waitFor()
  assert.ok(await button(page, '▶ Run TestSuite').isEnabled())
  console.log('  還原有效版後可重新測試')
  assert.ok(!bypass, bypass)
}

const warnsOnLeave = page => page.evaluate(() =>
  !window.dispatchEvent(new Event('beforeunload', { cancelable: true })))

async function expectDialog(page, type, action) {
  const [actual] = await Promise.all([
    page.waitForEvent('dialog').then(async dialog => {
      if (type === 'beforeunload') await dialog.accept()
      else await dialog.dismiss()
      return dialog.type()
    }),
    action(),
  ])
  assert.equal(actual, type)
}

async function verifyFiles(page) {
  await button(page, 'Split').click()
  const source = await yaml(page).inputValue()
  const upload = (name, text) => page.getByLabel('選擇 YAML 檔案').setInputFiles({
    name, mimeType: 'application/yaml', buffer: Buffer.from(text),
  })
  // Hold the first result until the second file is visible, independent of disk speed.
  await page.evaluate(() => {
    const read = File.prototype.arrayBuffer
    File.prototype.arrayBuffer = async function () {
      File.prototype.arrayBuffer = read
      const bytes = await read.call(this)
      await new Promise(resolve => { window.finishRead = resolve })
      return bytes
    }
  })
  await upload('slow.yaml', '# slow\n' + source)
  await page.waitForFunction(() => !!window.finishRead)
  const latest = '# 新檔\n' + source
  await upload('最新.yml', latest)
  const filename = page.locator('.filename', { hasText: '最新.yml' })
  await filename.waitFor()
  await page.evaluate(() => window.finishRead())
  assert.equal(await yaml(page).inputValue(), latest)
  assert.equal(await warnsOnLeave(page), false)

  const invalid = latest + '\nbroken: ['
  await yaml(page).fill(invalid)
  await page.getByText('變更尚未匯出').waitFor()
  await expectDialog(page, 'beforeunload', () => page.reload())
  await filename.waitFor()
  assert.equal(await yaml(page).inputValue(), invalid)
  await page.getByText('變更尚未匯出').waitFor()
  assert.equal(await warnsOnLeave(page), true)
}

async function verifySaveFailure(page) {
  // Fail one write on a clean document to isolate the save error from dirty edits.
  await page.evaluate(() => {
    const save = Storage.prototype.setItem
    Storage.prototype.setItem = function () {
      Storage.prototype.setItem = save
      throw new DOMException('Full', 'QuotaExceededError')
    }
  })
  const save = button(page, '儲存草稿')
  await save.click()
  await page.getByText('Sandbox · 儲存失敗，請重試').waitFor()
  assert.equal(await warnsOnLeave(page), true)
  const host = page.getByLabel('開啟來源')
  await expectDialog(page, 'confirm', () => host.selectOption({ index: 1 }))
  assert.equal(await host.inputValue(), 'local')
  await save.click()
  await page.getByText('Sandbox · 已存本機').waitFor()
  assert.equal(await warnsOnLeave(page), false)
}

async function verifyManager(page) {
  const [a, b] = instances
  const frame = page.frameLocator('iframe[title="Boxer Editor"]')
  const open = button(page, '全螢幕開啟 Editor')
  await open.click()
  await button(frame, 'Split').click()
  const originalA = await yaml(frame).inputValue()
  assert.equal(parse(originalA).metadata.name, a.route.name)
  const draftA = originalA.replace('status: 200', 'status: 201') + '# 合成實例 A 草稿\n'
  await yaml(frame).fill(draftA)
  await frame.getByText('Sandbox · 已存本機', { exact: true }).waitFor()
  await button(frame, '預覽差異').click()
  assert.deepEqual(await frame.locator('.compare pre').allTextContents(), ['線上版本\n200', '草稿\n201'])
  await frame.getByText('此實例僅支援預覽與匯出草稿。', { exact: true }).waitFor()
  assert.equal(await button(frame, '儲存至此實例…').count(), 0)
  await button(frame, '返回原實例').click()
  await page.locator('iframe[title="Boxer Editor"]').waitFor({ state: 'detached' })

  await open.click()
  await button(frame, 'Split').click()
  assert.equal(await yaml(frame).inputValue(), draftA)
  await button(frame, '返回原實例').click()
  await page.locator('iframe[title="Boxer Editor"]').waitFor({ state: 'detached' })
  await page.evaluate(url => history.pushState({}, '', url), b.page)
  await page.getByRole('status').filter({ hasText: b.route.id }).waitFor()
  await open.click()
  await button(frame, 'Split').click()
  const originalB = await yaml(frame).inputValue()
  const docB = parse(originalB)
  assert.equal(docB.metadata.name, b.route.name)
  assert.deepEqual(docB.spec.nodes, b.plugin.config.nodes)
  assert.ok(!originalB.includes('# 合成實例 A 草稿'))
  await button(frame, '返回原實例').click()
  await page.locator('iframe[title="Boxer Editor"]').waitFor({ state: 'detached' })
  console.log('  實際宿主與 iframe：A 200→201 草稿預覽、返回及重開保留；同頁切換 B 仍為原始設定')
}

async function verifyTheme(page) {
  const theme = page.getByLabel('主題')
  const light = page.locator('.bx[data-theme="light"]')
  const dark = page.locator('.bx[data-theme="dark"]')
  await theme.selectOption('dark')
  await dark.waitFor()
  assert.equal(await dark.evaluate(el => getComputedStyle(el).backgroundColor), 'rgb(16, 20, 28)')
  await theme.selectOption('light')
  await light.waitFor()
  assert.equal(await light.evaluate(el => getComputedStyle(el).backgroundColor), 'rgb(244, 246, 249)')
  await theme.selectOption('auto')
  await page.emulateMedia({ colorScheme: 'dark' })
  await dark.waitFor()
  await page.emulateMedia({ colorScheme: 'light' })
  await light.waitFor()
  console.log('  手動深淺色及跟隨系統切換')
}

async function main() {
  const server = fixtureServer()
  let browser
  let failures = 0
  const allCases = [
    ['suite', 'active-only 與整套 TestSuite', '/', verifySuite],
    ['jq', 'jq Playground', '/', verifyJq],
    ['yaml', '錯誤 YAML 與測試封鎖', '/', verifyYaml],
    ['files', '匯入競爭與錯誤草稿重開', '/', verifyFiles],
    ['save', '儲存失敗、取消離開與重試', '/', verifySaveFailure],
    ['manager', 'Manager 實例隔離', instances[0].page, verifyManager],
    ['theme', '主題切換', '/', verifyTheme],
  ]
  const selected = process.argv[2]
  const cases = allCases.filter(([id]) => !selected || id === selected)
  assert.ok(cases.length, '案例代號：' + allCases.map(([id]) => id).join(', '))
  try {
    server.listen(0, '127.0.0.1')
    await once(server, 'listening')
    const origin = `http://127.0.0.1:${server.address().port}`
    browser = await chromium.launch({ executablePath: chrome, headless: true, chromiumSandbox: true, timeout: 10000 })
    console.log(`Node ${process.version} · Playwright ${require('playwright-core/package.json').version} · Chrome ${browser.version()} · ${origin} · dist · 1440×900 · zh-TW`)
    for (const [id, name, url, verify] of cases) {
      const start = requests.length
      const problems = []
      const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, locale: 'zh-TW', colorScheme: 'light', serviceWorkers: 'block' })
      await context.route('**/*', route => {
        const request = route.request()
        if (new URL(request.url()).origin === origin && request.method() === 'GET') return route.continue()
        problems.push(`阻擋請求 ${request.method()} ${request.url()}`)
        return route.abort()
      })
      await context.routeWebSocket('**/*', socket => {
        problems.push(`阻擋 WebSocket ${socket.url()}`)
        return socket.close()
      })
      const page = await context.newPage()
      page.setDefaultTimeout(7000)
      page.setDefaultNavigationTimeout(15000)
      page.on('pageerror', error => problems.push(error.message))
      page.on('console', message => { if (message.type() === 'error') problems.push(message.text()) })
      context.on('response', response => { if (response.status() >= 400) problems.push(`HTTP ${response.status()} ${response.url()}`) })
      try {
        await page.goto(origin + url, { waitUntil: 'networkidle' })
        await verify(page)
        assert.deepEqual(problems, [])
        console.log(`PASS ${name}`)
      } catch (error) {
        failures++
        console.error(`FAIL ${name}`, error.message, problems)
        await page.screenshot({ path: path.join(screenshots, `boxer-b4-${id}-fail.png`), fullPage: true, timeout: 3000 }).catch(() => {})
      } finally {
        await context.close()
        const rows = requests.slice(start)
        const workers = rows.filter(row => row.url.endsWith('/engine/worker.js') && row.status === 200).length
        const api = rows.filter(row => /^\/sales\/(plugins|routes)\/[\da-f-]+$/.test(row.url)).length
        console.log(`  本機 HTTP ${rows.length} · WASM ${wasmLoads(rows)} · Worker ${workers} · 合成 API ${api} · 阻擋／瀏覽器錯誤 ${problems.length}`)
      }
    }
  } finally {
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
  }
  console.log(`驗證結束 · 失敗 ${failures}/${cases.length}`)
  if (failures) process.exitCode = 1
}

main().catch(error => {
  console.error('環境或執行失敗', error)
  process.exitCode = 1
})
