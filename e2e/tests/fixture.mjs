import fs from 'node:fs'
import path from 'node:path'
import { test as base, expect } from '@playwright/test'

const LOCAL = ['127.0.0.1', 'localhost']
// Local topics of the sandbox mrdash; removed before every test, so the import from comments runs again.
export const topicsFile = path.join(process.env.E2E_SANDBOX || '', 'config', 'mrdash', 'topics.json')

// The page loads Google Fonts; tests never leave the machine.
export async function blockExternal(context) {
  await context.route((url) => !LOCAL.includes(url.hostname), (r) => r.abort())
}

export const test = base.extend({
  baseURL: async ({}, use) => use(process.env.MRDASH_URL),
  context: async ({ context }, use) => { await blockExternal(context); await use(context) },
  // Every test starts from fresh fixtures, no recorded mutations, empty settings and a fresh snapshot.
  fake: [async ({ request }, use) => {
    const fake = process.env.FAKE_URL
    await request.post(`${fake}/__reset`)
    await request.put('/api/settings', { data: { tab: '', groupBy: {}, collapsed: {} } })
    fs.rmSync(topicsFile, { force: true })
    await request.get('/api/data?refresh=1')
    await use({
      mutations: async () => (await request.get(`${fake}/__mutations`)).json(),
    })
  }, { auto: true }],
})

export { expect }

export const row = (page, ref) => page.locator(`[data-testid=mr-row][data-ref="${ref}"]`)
export const openTab = (page, name) => page.getByRole('navigation').getByRole('button', { name }).click()
export const open = (r) => r.locator('button.head').click()
// My MRs has 9 fixture MRs; the 2 drafts sit folded in one "Drafts" line, so 7 rows show.
export const MINE_ROWS = 7
export const expandDrafts = (page) => page.locator('[data-testid=group-head][data-group=draft]').click()
// The claim button in the opened panel (the row's own "+ Claim" has the same accessible name).
export const panelButton = (r, name) => r.locator('.panel').getByRole('button', { name, exact: true })
