// Own mrdash with fast polling against the shared fake GitLab: changes show up without a reload.
import { test, expect } from '@playwright/test'
import { blockExternal } from './fixture.mjs'
import { makeSandbox, startMrdash } from '../harness.mjs'

const FAKE = process.env.FAKE_URL
const B = 'acme/api'
let sandbox, mrdash
const requests = async () => (await fetch(`${FAKE}/__requests`)).json()

test.beforeAll(async () => {
  await fetch(`${FAKE}/__reset`, { method: 'POST' })
  sandbox = makeSandbox()
  mrdash = await startMrdash(sandbox, FAKE, 0, { MRDASH_POLL_SECONDS: '1', MRDASH_FAST_POLL_SECONDS: '0.5' })
})
test.afterAll(async () => {
  await mrdash?.stop()
  const called = sandbox?.glabWasCalled()
  sandbox?.remove()
  expect(called, 'mrdash called glab').toBeFalsy()
})

test('a change in GitLab shows up live: the row lights up, an open panel and typed text stay', async ({ page, context }) => {
  await blockExternal(context)
  await page.goto(mrdash.url)
  const row = page.locator('[data-testid=mr-row][data-ref="api!106"]')
  await expect(row).toBeVisible()
  await expect(page.getByTestId('live')).toHaveClass(/on/)
  await expect(page.getByTestId('freshness')).toContainText(/updated \d+ s ago/)
  await row.locator('button.head').click()
  await row.getByLabel('Topic', { exact: true }).fill('half typed')
  const before = await requests()

  await fetch(`${FAKE}/__touch?ref=${B}!106&title=${encodeURIComponent('Renamed in GitLab')}`, { method: 'POST' })
  await expect(row).toContainText('Renamed in GitLab', { timeout: 5000 })
  await expect(row).toHaveClass(/flash/)
  await expect(row.getByLabel('Topic', { exact: true })).toHaveValue('half typed') // no rebuild, no reload
  const after = await requests()
  expect(after.one - before.one).toBe(1) // only that MR was read again
  expect(after.all - before.all).toBeLessThan(12) // a few light polls, never a full load
})

test('a pipeline that moves on is caught by the fast check, without updatedAt', async ({ page, context }) => {
  await blockExternal(context)
  await page.goto(mrdash.url)
  const row = page.locator('[data-testid=mr-row][data-ref="api!104"]') // pipeline RUNNING
  await expect(row).toBeVisible()
  await fetch(`${FAKE}/__pipeline?ref=${B}!104&status=FAILED`, { method: 'POST' })
  await expect(row.getByTestId('status-badge')).toHaveText('Pipeline failed', { timeout: 5000 })
})

test('no open page: no polling; a page that comes back polls at once', async ({ page, context }) => {
  await blockExternal(context)
  await page.goto(mrdash.url)
  await expect(page.getByTestId('live')).toHaveClass(/on/)
  await page.close()
  await new Promise((r) => setTimeout(r, 500))
  const idle = await requests()
  await new Promise((r) => setTimeout(r, 2500))
  expect((await requests()).poll - idle.poll).toBe(0) // nobody looks: GitLab is left alone
  const back = await context.newPage()
  await fetch(`${FAKE}/__touch?ref=${B}!105&title=${encodeURIComponent('Changed while away')}`, { method: 'POST' })
  await back.goto(mrdash.url)
  await expect(back.locator('[data-testid=mr-row][data-ref="api!105"]')).toContainText('Changed while away', { timeout: 5000 })
})

test('a second serve sees the first, says so and stops', async () => {
  const { spawnSync } = await import('node:child_process')
  const { binary } = await import('../harness.mjs')
  const r = spawnSync(binary, ['serve', '--addr', '127.0.0.1:1'], { env: sandbox.env(FAKE), encoding: 'utf8', timeout: 10000 })
  expect(r.status).toBe(0)
  expect(r.stdout).toContain(`already running on ${mrdash.url}`)
})

test('mrdash view uses the running serve: one light poll, no full load', async () => {
  const { spawnSync } = await import('node:child_process')
  const { binary } = await import('../harness.mjs')
  const before = await requests()
  const r = spawnSync(binary, ['view', 'mine'], { env: sandbox.env(FAKE), encoding: 'utf8', timeout: 10000 })
  expect(r.status, r.stderr).toBe(0)
  expect(JSON.parse(r.stdout).map((m) => m.ref)).toContain('api!106')
  const after = await requests()
  expect(after.all - before.all).toBeLessThanOrEqual(3) // a poll (and maybe a re-read), never the ~20 of a full load
})
