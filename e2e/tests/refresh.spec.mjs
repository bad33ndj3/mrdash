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
