const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const path = require('node:path')
const { pathToFileURL } = require('node:url')
const { chromium } = require('playwright-core')

const frontend = path.resolve(__dirname, '../../../frontend/b1')
const sample = readFileSync(path.join(frontend, 'prototype/example.yaml'), 'utf8')
const chrome = process.env.CHROME_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
const screenshot = '/tmp/boxer-b1-ui.png'
const errorScreenshot = '/tmp/boxer-b1-ui-yaml.png'
const button = (page, name) => page.getByRole('button', { name, exact: true })
const source = (page, label) => page.getByLabel('開啟來源').selectOption({ label })
const yaml = page => page.getByRole('textbox', { name: 'YAML 原始碼' })
const theme = (page, value) => page.getByLabel('主題').selectOption(value)
const events = page => page.locator('.trace .event')

async function verifySources(page) {
  await source(page, 'Manager A')
  await page.getByText('內容相同', { exact: true }).waitFor()
  await button(page, '內嵌編輯器').click()
  await page.locator('.embed .editor').waitFor()
  await button(page, 'Split').click()
  assert.equal(await yaml(page).inputValue(), sample)
  const draftA = sample.replace('name: customer-overview', 'name: customer-ui-a') + '# browser A\n'
  await yaml(page).fill(draftA)
  await page.getByText('Sandbox · 已存本機', { exact: true }).waitFor()
  await button(page, '展開全螢幕').click()
  assert.equal(await page.locator('.embed').count(), 0)
  assert.equal(await yaml(page).inputValue(), draftA)
  await button(page, '← 返回實例').click()
  assert.deepEqual(await page.locator('.compare pre').allTextContents(), [draftA, sample])

  await source(page, 'Manager B')
  const originalB = sample.replace('customer-overview', 'customer-summary')
  assert.deepEqual(await page.locator('.compare pre').allTextContents(), [originalB, originalB])
  await button(page, '全螢幕開啟').click()
  await button(page, 'Split').click()
  await yaml(page).fill(originalB + '# browser B\n')
  await button(page, '取消變更').click()
  assert.equal(await yaml(page).inputValue(), originalB)
  await button(page, '← 返回實例').click()
  await page.getByText('內容相同', { exact: true }).waitFor()

  await source(page, '本機專案')
  await button(page, 'Split').click()
  assert.equal(await yaml(page).inputValue(), sample)
  await source(page, 'Manager A')
  assert.deepEqual(await page.locator('.compare pre').allTextContents(), [draftA, sample])
  await page.reload({ waitUntil: 'networkidle' })
  await source(page, 'Manager A')
  assert.deepEqual(await page.locator('.compare pre').allTextContents(), [draftA, sample])
  await button(page, '內嵌編輯器').click()
  await button(page, 'Split').click()
  assert.equal(await yaml(page).inputValue(), draftA)
  console.log('  A 內嵌→展開→返回→重載保留草稿；B 取消與本機原文隔離')
}

async function verifyPermissions(page) {
  await source(page, 'Manager C · 缺來源')
  await page.getByText(/缺少 YAML 來源/).waitFor()
  assert.equal(await page.locator('.editor').count(), 0)
  assert.equal(await button(page, '全螢幕開啟').count(), 0)
  assert.equal(await button(page, '內嵌編輯器').count(), 0)
  await source(page, 'Manager D · 唯讀')
  await button(page, '內嵌編輯器').click()
  await page.getByText(/唯讀 · 無修改權限/).waitFor()
  await button(page, 'Split').click()
  assert.equal(await yaml(page).inputValue(), sample)
  assert.notEqual(await yaml(page).getAttribute('readonly'), null)
  assert.ok(await button(page, '儲存草稿').isDisabled())
  assert.ok(await button(page, '清除兩組對應').isDisabled())
  assert.ok(await button(page, '插入錯誤').isDisabled())
  console.log('  C 缺來源封鎖編輯；D YAML、儲存、對應均唯讀')
}

async function verifyTheme(page) {
  await page.locator('.bx[data-theme="light"]').waitFor()
  await theme(page, 'dark')
  const dark = page.locator('.bx[data-theme="dark"]')
  await dark.waitFor()
  assert.equal(await dark.evaluate(el => getComputedStyle(el).backgroundColor), 'rgb(16, 20, 28)')
  await theme(page, 'light')
  const light = page.locator('.bx[data-theme="light"]')
  await light.waitFor()
  assert.equal(await light.evaluate(el => getComputedStyle(el).backgroundColor), 'rgb(244, 246, 249)')
  await theme(page, 'auto')
  await page.emulateMedia({ colorScheme: 'dark' })
  await dark.waitFor()
  await page.emulateMedia({ colorScheme: 'light' })
  await page.locator('.bx[data-theme="light"]').waitFor()
  await button(page, '元件展示').click()
  await theme(page, 'dark')
  await dark.waitFor()
  await button(page, '切換抽屜').focus()
  await page.keyboard.press('Enter')
  await button(page, '關閉').waitFor()
  await button(page, '關閉').click()
  await button(page, '返回工作台').click()

  await source(page, 'Manager A')
  await button(page, '內嵌編輯器').click()
  for (const [width, height] of [[1280, 720], [1440, 900], [1920, 1080], [2560, 1440]]) {
    await page.setViewportSize({ width, height })
    for (const mode of ['內嵌', '全螢幕']) {
      const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth)
      assert.ok(scrollWidth <= width, `${width}×${height} ${mode} 根頁水平溢位 ${scrollWidth}`)
      const bounds = await button(page, '▶ 測試 Mock').boundingBox()
      assert.ok(bounds && bounds.x >= 0 && bounds.x + bounds.width <= width &&
        bounds.y >= 0 && bounds.y + bounds.height <= height, `${width}×${height} ${mode} Mock 按鈕位置`)
      await button(page, mode === '內嵌' ? '展開全螢幕' : '內嵌').click()
    }
    console.log(`  ${width}×${height} 內嵌／全螢幕根頁寬度、Mock 按鈕通過`)
  }
  console.log('  手動淺深色、自動系統色、元件展示鍵盤 Enter 通過')
}

async function traceRows(page) {
  return events(page).evaluateAll(rows => rows.map(row => [
    row.querySelector('b').textContent,
    row.querySelector('span').textContent,
    row.querySelector('code').textContent
  ]))
}

async function verifyPinRetry(page, requests) {
  await source(page, 'Manager A')
  await button(page, '全螢幕開啟').click()
  await theme(page, 'dark')
  const pin = page.getByRole('checkbox', { name: /Pin 客戶資料/ })
  const retry = page.getByRole('checkbox', { name: /保單 503 後重試一次/ })
  const before = requests.length
  await pin.check()
  assert.ok(await retry.isChecked())
  await page.getByText('⚑ Pin · 合成資料', { exact: true }).waitFor()
  const expected = [
    ['customer', 'Pin · 0 次呼叫', '0 ms'],
    ['policies', '✕ 503 #1', '60 ms'],
    ['policies', '等待', '100 ms'],
    ['policies', '✓ 200 #2', '80 ms'],
    ['compose', '✓ jq', '9 ms'],
    ['result', '✓ 200', '3 ms'],
  ]
  for (let step = 1; step <= expected.length; step++) {
    await button(page, '單步').click()
    assert.deepEqual(await traceRows(page), expected.slice(0, step))
  }
  await button(page, '▶ 測試 Mock').click()
  assert.deepEqual(await traceRows(page), expected)
  await page.getByText('Mock · 外部請求 0', { exact: true }).waitFor()
  await page.screenshot({ path: screenshot, fullPage: true })
  console.log('  Pin + 重試', JSON.stringify(await traceRows(page)))
  console.log('  Flow 全頁高度', await page.evaluate(() => document.documentElement.scrollHeight), 'px')

  await retry.uncheck()
  await page.getByText('結果過期，請重測', { exact: true }).waitFor()
  await button(page, '▶ 測試 Mock').click()
  assert.deepEqual(await traceRows(page), expected.slice(0, 2))
  assert.equal(await page.getByText('結果過期，請重測', { exact: true }).count(), 0)
  await pin.uncheck()
  await page.getByText('結果過期，請重測', { exact: true }).waitFor()
  await button(page, '▶ 測試 Mock').click()
  assert.deepEqual(await traceRows(page), [['customer', '✓ 200', '85 ms'], expected[1]])
  await page.waitForLoadState('networkidle')
  assert.equal(requests.length - before, 0, 'Mock 操作期間出現瀏覽器請求')
  console.log('  取消重試停在 503；取消 Pin 變為 85 ms；Mock 操作瀏覽器請求 0')
}

async function verifyYaml(page) {
  await button(page, 'Split').click()
  const initial = await yaml(page).inputValue()
  const invalid = initial + '\n' + 'broken: ['
  await button(page, '插入錯誤').click()
  assert.equal(await yaml(page).inputValue(), invalid)
  const issue = page.getByRole('button', { name: /未同步 · 第 \d+ 行，第 \d+ 欄/ })
  await issue.waitFor()
  assert.ok(await button(page, '▶ 測試 Mock').isDisabled())
  assert.ok(await button(page, '單步').isDisabled())
  assert.ok(await button(page, '清除兩組對應').isDisabled())
  assert.equal(await page.locator('.diagram path.missing').count(), 0)
  assert.equal(await page.locator('.diagram button.port:disabled, .diagram button.target:disabled').count(), 4)
  await issue.click()
  const caret = await yaml(page).evaluate(el => ({
    focused: document.activeElement === el,
    start: el.selectionStart,
    end: el.selectionEnd,
  }))
  assert.ok(caret.focused && caret.start >= initial.length && caret.end <= invalid.length)
  console.log('  診斷', await issue.innerText(), '游標', caret)
  await page.screenshot({ path: errorScreenshot, fullPage: true })
  console.log('  Split 畫布寬度', await page.locator('.canvas .scroll').evaluate(el => ({
    visible: el.clientWidth,
    content: el.scrollWidth,
  })))

  await page.reload({ waitUntil: 'networkidle' })
  assert.equal(await yaml(page).inputValue(), invalid)
  await issue.waitFor()
  await yaml(page).fill(invalid + ']')
  await page.getByText('✓ 對應完整', { exact: true }).waitFor()
  assert.ok(await button(page, '▶ 測試 Mock').isEnabled())
  await button(page, 'Flow').click()
  await button(page, 'Split').click()
  assert.equal(await yaml(page).inputValue(), invalid + ']')
  await yaml(page).fill(initial)
  await button(page, '插入錯誤').click()
  await button(page, '還原有效版').click()
  assert.equal(await yaml(page).inputValue(), initial)
  await page.getByText('✓ 對應完整', { exact: true }).waitFor()
  console.log('  錯誤原文重載仍保留；補上 ] 及還原有效版均恢復')
}

async function main() {
  const vite = require.resolve('vite', { paths: [frontend] })
  const { createServer } = await import(pathToFileURL(vite).href)
  const server = await createServer({
    root: frontend,
    logLevel: 'error',
    server: { host: '127.0.0.1', port: 0, strictPort: true, hmr: false },
  })
  let browser
  let failures = 0
  try {
    await server.listen()
    const url = server.resolvedUrls.local[0]
    const origin = new URL(url).origin
    browser = await chromium.launch({ executablePath: chrome, headless: true, chromiumSandbox: true, timeout: 10000 })
    console.log(`Node ${process.version} · Chrome ${browser.version()} · ${url} · 1440×900 · zh-TW`)
    for (const [id, name, verify] of [
      ['sources', 'UX01 來源與草稿', verifySources],
      ['permissions', 'UX06 缺來源與唯讀', verifyPermissions],
      ['theme', 'UX05 主題與桌面基本布局', verifyTheme],
      ['pin', 'UX04 Pin 與重試', verifyPinRetry],
      ['yaml', 'UX03 錯誤 YAML', verifyYaml],
    ]) {
      const context = await browser.newContext({
        viewport: { width: 1440, height: 900 },
        deviceScaleFactor: 1,
        locale: 'zh-TW',
        colorScheme: 'light',
        serviceWorkers: 'block',
      })
      const requests = []
      const problems = []
      await context.route('**/*', route => {
        const request = route.request()
        if (new URL(request.url()).origin === origin) return route.continue()
        problems.push('阻擋非本機請求 ' + request.url())
        return route.abort()
      })
      await context.routeWebSocket('**/*', socket => {
        const target = new URL(socket.url())
        if (target.hostname === '127.0.0.1' && target.port === new URL(url).port) return socket.connectToServer()
        problems.push('阻擋非本機 WebSocket ' + socket.url())
        return socket.close()
      })
      context.on('request', request => requests.push([request.method(), request.resourceType(), request.url()]))
      context.on('response', response => {
        if (response.status() >= 400) problems.push(`HTTP ${response.status()} ${response.url()}`)
      })
      const page = await context.newPage()
      page.setDefaultTimeout(4000)
      page.setDefaultNavigationTimeout(12000)
      page.on('pageerror', error => problems.push(error.message))
      page.on('console', message => {
        if (message.type() === 'error') problems.push(message.text())
      })
      try {
        await page.goto(url, { waitUntil: 'networkidle' })
        await page.getByLabel('開啟來源').waitFor()
        await verify(page, requests)
        assert.deepEqual(problems, [])
        console.log(`PASS ${name} · 請求 ${requests.length} · 瀏覽器錯誤 0`)
      } catch (error) {
        failures++
        console.error(`FAIL ${name}`, error.message, problems)
        await page.screenshot({ path: `/tmp/boxer-b1-${id}-fail.png`, fullPage: true, timeout: 3000 }).catch(() => {})
      } finally {
        await context.close()
      }
    }
  } finally {
    await browser?.close()
    await server.close()
  }
  console.log(`驗證結束 · 失敗 ${failures}/5`)
  if (failures) process.exitCode = 1
}

main().catch(error => {
  console.error('環境或執行失敗', error)
  process.exitCode = 1
})
