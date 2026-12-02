// Latency budget: GitLab is slow (1.5 s per answer) and the rate limiter is starved, like right
// after a full load. Interactive feedback must not wait for either: the dialog fills from the
// local snapshot (< 300 ms) and Apply shows its result at once.
import { test, expect } from '@playwright/test'
import { startFake } from '../fake-gitlab.mjs'
import { makeSandbox, startMrdash } from '../harness.mjs'
import { blockExternal } from './fixture.mjs'

const BUDGET = 300
let fake, sandbox, mrdash

test.beforeAll(async () => {
  fake = await startFake()
  sandbox = makeSandbox()
  // First a fast mrdash fills the disk cache; then a throttled one starts from it.
  const warm = await startMrdash(sandbox, fake.url)
  await fetch(`${warm.url}/api/data?refresh=1`)
  await warm.stop()
  await fetch(`${fake.url}/__delay?ms=1500`, { method: 'POST' })
  mrdash = await startMrdash(sandbox, fake.url, 0, { MRDASH_RATE_PER_MIN: '6', MRDASH_RATE_BURST: '1' })
})

test.afterAll(async () => {
  await mrdash?.stop()
  await fake?.close()
  const called = sandbox?.glabWasCalled()
  sandbox?.remove()
  expect(called, 'mrdash called glab').toBeFalsy()
})

const rows = (page) => page.getByTestId('mr-row')

async function select(page, n) {
  await expect(rows(page).first()).toBeVisible()
  for (let i = 0; i < n; i++) await rows(page).nth(i).getByTestId('select-mr').click({ force: true })
}

for (const n of [1, 5]) {
  test(`bulk dialog shows its plan within ${BUDGET} ms for ${n} MR(s), with slow GitLab and a starved limiter`, async ({ page, context }) => {
    await blockExternal(context)
    const t0 = Date.now()
    await page.goto(mrdash.url)
    await expect(rows(page).first()).toBeVisible()
    expect(Date.now() - t0, 'page shows rows from the cache, no GitLab wait').toBeLessThan(3000)
    await select(page, n)

    const t = Date.now()
    await page.getByTestId('bulk-draft').click()
    await expect(page.getByTestId('dialog')).toBeVisible()
    await expect(page.getByTestId('dialog-loading')).toHaveCount(0, { timeout: BUDGET })
    expect(Date.now() - t).toBeLessThan(BUDGET)
    await expect(page.getByTestId('dialog')).toContainText(/MRs?:|None of the selected|Skipped/)
  })
}

test(`single-MR dialog shows its plan within ${BUDGET} ms; Apply shows the result at once`, async ({ page, context }) => {
  await blockExternal(context)
  await page.goto(mrdash.url)
  const r = page.locator('[data-testid=mr-row][data-ref="api!106"]')
  await r.locator('button.head').click()
  const btn = r.locator('[data-testid=mr-action][data-action=automerge_on]')

  let t = Date.now()
  await btn.click()
  await expect(page.getByTestId('dialog')).toContainText('auto-merge on', { timeout: BUDGET })
  expect(Date.now() - t).toBeLessThan(BUDGET)

  t = Date.now()
  await page.getByTestId('confirm').click()
  await expect(page.getByTestId('dialog')).toHaveCount(0)
  await expect(r.locator('[data-testid=mr-action][data-action=automerge_off]')).toBeVisible() // optimistic
  expect(Date.now() - t).toBeLessThan(BUDGET)
})
