import { test, expect, openTab, row } from './fixture.mjs'

test('Copy puts a person\'s open MRs on the clipboard, by status', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.goto('/')
  await openTab(page, 'By person')
  const bob = page.locator('[data-testid=person][data-user=bob]')
  await bob.getByTestId('copy-person').click()
  await expect(bob.getByTestId('copy-person')).toHaveText('Copied')
  const text = await page.evaluate(() => navigator.clipboard.readText())
  expect(text).toMatch(/^[A-Z][^\n]+\n- https:\/\/.+ - .+/)
  const titles = [...text.matchAll(/^- \S+ - (.+)$/gm)].map((m) => m[1])
  expect(titles.length).toBeGreaterThan(0)
  expect(text).toContain('\n\n') // at least two statuses for Bob in the fixtures
  // The server formats it: CLI and button share the same text.
  const api = await (await page.request.get('/api/copy?person=bob')).text()
  expect(text).toBe(api)
  await page.screenshot({ path: process.env.COPY_SHOT || 'test-results/copy.png' })
})

test('Row copy button puts one line on the clipboard and does not open or select the row', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.goto('/')
  const r = row(page, 'api!107')
  await r.hover()
  const btn = r.getByRole('button', { name: 'Copy api!107' })
  await btn.click()
  await expect(btn).toHaveAttribute('title', 'Copied')
  const text = await page.evaluate(() => navigator.clipboard.readText())
  expect(await (await page.request.get('/api/copy?mr=api!107')).text()).toBe(text)
  expect(text.trim().split('\n').filter((l) => l.startsWith('- https://'))).toHaveLength(1)
  await expect(r.locator('.panel')).toHaveCount(0) // row stays closed
  await expect(page.getByTestId('action-bar')).toHaveCount(0) // and unselected
  await expect(r.getByTestId('select-mr')).not.toBeChecked()
})
