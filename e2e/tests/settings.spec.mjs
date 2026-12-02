import fs from 'node:fs'
import { test, expect, blockExternal, openTab, MINE_ROWS } from './fixture.mjs'
import { makeSandbox, startMrdash } from '../harness.mjs'

// Own mrdash with own config dir, so restarting it cannot disturb the shared one.
test('settings survive a restart of mrdash and a fresh browser', async ({ browser }) => {
  const sandbox = makeSandbox()
  let server = await startMrdash(sandbox, process.env.FAKE_URL)
  try {
    const ctx1 = await browser.newContext()
    await blockExternal(ctx1)
    const page1 = await ctx1.newPage()
    await page1.goto(server.url)
    await expect(page1.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
    await page1.getByTestId('groupby').selectOption('reviewer')
    await page1.getByTestId('group-head').filter({ hasText: 'Anna Jansen' }).click()
    await page1.locator('[data-testid=filter][data-status=draft]').click()
    await openTab(page1, 'To review') // the last tab is remembered too

    const saved = () => (fs.existsSync(sandbox.settingsFile) ? JSON.parse(fs.readFileSync(sandbox.settingsFile, 'utf8')) : null)
    await expect.poll(saved).toMatchObject({ tab: 'review', groupBy: { mine: 'reviewer' }, filters: { mine: 'draft' }, collapsed: { mine: ['reviewer:anna'] } })
    await ctx1.close()

    await server.stop()
    server = await startMrdash(sandbox, process.env.FAKE_URL, server.port)

    const ctx2 = await browser.newContext() // no cookies, no local storage: only the server remembers
    await blockExternal(ctx2)
    const page2 = await ctx2.newPage()
    await page2.goto(server.url)
    await expect(page2.getByRole('navigation').getByRole('button', { name: 'To review' })).toHaveAttribute('aria-current', 'page')
    await openTab(page2, 'My MRs')
    await expect(page2.getByTestId('groupby')).toHaveValue('reviewer')
    await expect(page2.locator('[data-testid=filter][data-status=draft]')).toHaveAttribute('aria-pressed', 'true')
    await page2.locator('[data-testid=filter][data-status=draft]').click() // back to all, to see the groups
    await expect(page2.getByTestId('group-head').filter({ hasText: 'Anna Jansen' })).toHaveAttribute('aria-expanded', 'false')
    await expect(page2.getByTestId('group-head').filter({ hasText: 'Bob de Vries' })).toHaveAttribute('aria-expanded', 'true')
    await ctx2.close()
  } finally {
    await server.stop()
    const called = sandbox.glabWasCalled()
    sandbox.remove()
    expect(called, 'mrdash called glab').toBe(false)
  }
})
