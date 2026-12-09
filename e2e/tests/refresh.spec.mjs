// Own mrdash with the default (slow) poll intervals: only a click can catch a change this fast.
import { test, expect } from '@playwright/test'
import { blockExternal } from './fixture.mjs'
import { makeSandbox, startMrdash } from '../harness.mjs'

const FAKE = process.env.FAKE_URL
const B = 'acme/api'
let sandbox, mrdash

test.beforeAll(async () => {
  await fetch(`${FAKE}/__reset`, { method: 'POST' })
  sandbox = makeSandbox()
  mrdash = await startMrdash(sandbox, FAKE, 0)
})
test.afterAll(async () => {
  await fetch(`${FAKE}/__reset`, { method: 'POST' })
  await mrdash?.stop()
  sandbox?.remove()
})

test('Refresh catches a change that does not bump updatedAt', async ({ page, context }) => {
  await blockExternal(context)
  await page.goto(mrdash.url)
  const row = page.locator('[data-testid=mr-row][data-ref="api!107"]') // ready, pipeline SUCCESS, not busy
  await expect(row.getByTestId('status-badge')).toHaveText('Ready to merge')
  await fetch(`${FAKE}/__pipeline?ref=${B}!107&status=FAILED`, { method: 'POST' }) // updatedAt stays
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(row.getByTestId('status-badge')).toHaveText('Pipeline failed', { timeout: 5000 })
})

test('Refresh during a slow full load answers in seconds, the full load goes on beside it', async ({ page, context }) => {
  await blockExternal(context)
  await page.goto(mrdash.url)
  const row = page.locator('[data-testid=mr-row][data-ref="api!107"]')
  await fetch(`${FAKE}/__pipeline?ref=${B}!107&status=FAILED`, { method: 'POST' })
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(row.getByTestId('status-badge')).toHaveText('Pipeline failed')
  await fetch(`${FAKE}/__slow?ms=8000`, { method: 'POST' }) // a full load now takes 8 s or more
  await page.getByTestId('full-refresh').click()
  await expect(page.getByTestId('freshness-extra')).toHaveText(/reloading all/)
  await fetch(`${FAKE}/__pipeline?ref=${B}!107&status=SUCCESS`, { method: 'POST' }) // retried and green
  const clicked = Date.now()
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(row.getByTestId('status-badge')).toHaveText('Ready to merge', { timeout: 5000 })
  expect(Date.now() - clicked).toBeLessThan(5000)
  await expect(page.getByTestId('freshness')).toContainText(/Checked \d+ s ago/)
  await expect(page.getByTestId('freshness-extra')).toHaveText(/reloading all/) // still running
  await fetch(`${FAKE}/__slow?ms=0`, { method: 'POST' })
  await expect(page.getByTestId('freshness-extra')).toHaveCount(0, { timeout: 30000 })
  await expect(row.getByTestId('status-badge')).toHaveText('Ready to merge') // the full load did not undo it
})

test('two Full refresh clicks share one full load', async ({ request }) => {
  await fetch(`${FAKE}/__slow?ms=1500`, { method: 'POST' })
  const before = await (await fetch(`${FAKE}/__requests`)).json()
  const one = request.get(`${mrdash.url}/api/data?refresh=1`)
  await new Promise((r) => setTimeout(r, 300))
  const two = request.get(`${mrdash.url}/api/data?refresh=1`)
  await Promise.all([one, two])
  const after = await (await fetch(`${FAKE}/__requests`)).json()
  await fetch(`${FAKE}/__slow?ms=0`, { method: 'POST' })
  const solo = await (async () => {
    const b = await (await fetch(`${FAKE}/__requests`)).json()
    await request.get(`${mrdash.url}/api/data?refresh=1`)
    const a = await (await fetch(`${FAKE}/__requests`)).json()
    return a.all - b.all
  })()
  expect(after.all - before.all).toBeLessThan(solo * 1.5) // one load, not two
})
