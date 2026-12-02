// `make screenshots`: one PNG per view, light and dark, into docs/screenshots/.
// Default: starts the fake GitLab and mrdash in a sandbox (fixed fixture data, no real people or MRs).
// SHOT_URL=http://127.0.0.1:7420 SHOT_DIR=... uses a running mrdash instead (real data: never commit those).
// Against a running mrdash every write is blocked except dry runs, so a screenshot can never change GitLab.
import fs from 'node:fs'
import path from 'node:path'
import { chromium } from '@playwright/test'
import { startFake } from './fake-gitlab.mjs'
import { makeSandbox, startMrdash, repoRoot } from './harness.mjs'

const outDir = process.env.SHOT_DIR || path.join(repoRoot, 'docs', 'screenshots')
const external = process.env.SHOT_URL
fs.mkdirSync(outDir, { recursive: true })

let fake, sandbox, mrdash, base
if (external) {
  base = external
} else {
  fake = await startFake()
  sandbox = makeSandbox()
  mrdash = await startMrdash(sandbox, fake.url)
  base = mrdash.url
  // One write to the fake, so the audit log has a row to show.
  await fetch(`${base}/api/action`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'topic', ref: 'api!107', topic: 'dark mode' }) })
}

const browser = await chromium.launch()
const shots = [
  ['01-mijn-mrs', async (p) => { await p.goto(base + '/#mine') }],
  ['02-mijn-mrs-per-status', async (p) => { await p.goto(base + '/#mine'); await p.getByTestId('groupby').selectOption('status') }],
  ['03-detail-paneel', async (p) => { await p.goto(base + '/#mine'); await p.locator('[data-testid=mr-row] button.head').first().click() }],
  ['04-selectie', async (p) => {
    await p.goto(base + '/#mine')
    const boxes = p.getByTestId('select-mr')
    if (await boxes.count()) { await boxes.nth(0).click({ force: true }); await boxes.nth(1).click({ force: true }) }
  }],
  ['05-te-reviewen', async (p) => { await p.goto(base + '/#review') }],
  ['06-per-persoon', async (p) => { await p.goto(base + '/#people') }],
  ['07-per-onderwerp', async (p) => { await p.goto(base + '/#topics') }],
  ['08-op-te-pakken', async (p) => { await p.goto(base + '/#claimable') }],
  ['09-bevestiging', async (p) => {
    await p.goto(base + '/#claimable')
    await p.getByTestId('claim').first().click()
    await p.getByTestId('dialog').waitFor()
    await p.getByTestId('dialog-loading').waitFor({ state: 'detached' })
  }],
  ['10-auditlog', async (p) => { await p.goto(base + '/#audit') }],
  ['12-repo-filter', async (p) => {
    await p.goto(base + '/#mine')
    await p.getByTestId('repo-filter').click()
    await p.locator('[data-testid=repo-only][data-repo="acme/api"]').click()
    await p.locator('[data-testid=repo-option][data-repo="acme/web"]').click()
    await p.locator('[data-testid=repo-option][data-repo="acme/data"]').hover()
  }],
  ['11-settings', async (p) => { await p.goto(base + '/#settings'); await p.getByTestId('config').waitFor() }],
]

try {
  for (const scheme of ['light', 'dark']) {
    const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, colorScheme: scheme, deviceScaleFactor: 1 })
    const allowed = (h) => ['127.0.0.1', 'localhost'].includes(h) || ['gitlab.com', 'gravatar.com'].some((d) => h === d || h.endsWith('.' + d))
    await context.route((url) => !allowed(url.hostname), (r) => r.abort())
    // Never let a screenshot write: only dry runs pass.
    await context.route(/\/api\/(action|bulk)$/, (r) => {
      const body = r.request().postDataJSON() || {}
      return body.dryRun ? r.continue() : r.abort()
    })
    // Fresh settings for every shot, so a group-by from one shot does not leak into the next.
    const settings = external ? null : { tab: '', groupBy: {}, collapsed: {}, filters: {}, repos: {} }
    for (const [name, setup] of shots) {
      if (settings) await fetch(`${base}/api/settings`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(settings) })
      const page = await context.newPage()
      await setup(page)
      await page.getByTestId('mr-row').first().or(page.locator('.empty')).first().waitFor({ timeout: 60000 }).catch(() => {})
      await page.waitForTimeout(300)
      const file = path.join(outDir, `${name}-${scheme}.png`)
      await page.screenshot({ path: file, fullPage: true })
      console.log(file)
      await page.close()
    }
    await context.close()
  }

  // Hero shots for the README: zoomed in (device scale 2) on the two best moments.
  const heroes = [
    ['hero-list', async (p) => {
      await p.goto(base + '/#mine')
      await p.getByTestId('groupby').selectOption('status')
      const r = p.locator('[data-testid=mr-row][data-ref="api!106"]')
      if (await r.count()) await r.locator('button.head').click()
    }],
    ['hero-bulk', async (p) => {
      await p.goto(base + '/#mine')
      const boxes = p.getByTestId('select-mr')
      for (let i = 0; i < Math.min(3, await boxes.count()); i++) await boxes.nth(i).click({ force: true })
      await p.getByTestId('bulk-automerge-on').click()
      await p.getByTestId('dialog').waitFor()
      await p.getByTestId('dialog-loading').waitFor({ state: 'detached' })
    }],
  ]
  if (!external) {
    for (const scheme of ['light', 'dark']) {
      const context = await browser.newContext({ viewport: { width: 1280, height: 760 }, colorScheme: scheme, deviceScaleFactor: 2 })
      await context.route((url) => !['127.0.0.1', 'localhost'].includes(url.hostname), (r) => r.abort())
      for (const [name, setup] of heroes) {
        await fetch(`${base}/api/settings`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tab: '', groupBy: {}, collapsed: {}, filters: {}, repos: {} }) })
        const page = await context.newPage()
        await setup(page)
        await page.waitForTimeout(400)
        const file = path.join(outDir, `${name}-${scheme}.png`)
        await page.screenshot({ path: file })
        console.log(file)
        await page.close()
      }
      await context.close()
    }
  }
} finally {
  await browser.close()
  if (mrdash) await mrdash.stop()
  if (fake) await fake.close()
  if (sandbox) {
    const called = sandbox.glabWasCalled()
    sandbox.remove()
    if (called) throw new Error('mrdash called glab during screenshots')
  }
}
