// Run against a held managed.py lab with the packaged editor or Vite.
const { chromium, webkit } = require('playwright')
const assert = require('node:assert/strict')

async function verify(engine) {
  const browser = await engine.launch()
  try {
    const page = await browser.newPage({ viewport: { width: 1360, height: 900 } })
    page.setDefaultTimeout(8000)
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.goto('http://127.0.0.1:' + (Number(process.env.BOXER_EDITOR_PORT) || 5173) + '/')
    await page.getByRole('button', { name: /新建端點/ }).click()
    const method = page.getByRole('combobox', { name: '方法' })
    await method.focus()
    await page.keyboard.press('Tab')
    const heights = await page.locator('form .row label :is(input,select)').evaluateAll(
      fields => fields.map(field => field.getBoundingClientRect().height))
    assert.ok(heights.length >= 3 && new Set(heights).size === 1 && heights[0] > 0, JSON.stringify(heights))
    await page.getByRole('button', { name: '取消', exact: true }).click()
    await page.getByRole('button', { name: /Overview/ }).first().click()
    await page.getByLabel('客戶 ID', { exact: true }).fill('C001')
    await page.getByRole('button', { name: '執行模擬' }).click()
    await page.locator('strong:has-text("回應輸出 · HTTP 200") + pre').filter({ hasText: 'P01' }).waitFor()
    await page.getByRole('button', { name: '驗證與查看差異' }).click()
    await page.getByRole('button', { name: '確認發布' }).waitFor()
    assert.deepEqual(errors, [])
    console.log(engine.name(), 'control heights', heights, 'simulation and preview OK')
  } finally {
    await browser.close()
  }
}

;(async () => {
  for (const engine of [chromium, webkit]) await verify(engine)
})().catch(error => { console.error(error); process.exitCode = 1 })
