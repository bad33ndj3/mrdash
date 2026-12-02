import { execFileSync } from 'node:child_process'
import path from 'node:path'
import { test, expect, row, open, openTab, panelButton } from './fixture.mjs'
import { binary } from '../harness.mjs'

test('the audit log records real writes and never a dry run', async ({ page, request, fake }) => {
  const audit = async () => (await (await request.get('/api/audit')).json())
  const before = (await audit()).length

  // A dry run straight at the API: no mutation, no audit line.
  const dry = await request.post('/api/action', { data: { action: 'claim', ref: 'web!201', dryRun: true } })
  expect(dry.ok()).toBe(true)
  expect((await dry.json()).plan.dryRun).toBe(true)
  expect(await fake.mutations()).toEqual([])
  expect(await audit()).toHaveLength(before)

  // The same through the UI: the dialog is a dry run too.
  await page.goto('/')
  await openTab(page, 'Up for grabs')
  const r = row(page, 'web!201')
  await open(r)
  await panelButton(r, 'Claim').click()
  await expect(page.getByTestId('dialog')).toBeVisible()
  expect(await audit()).toHaveLength(before)
  await page.getByTestId('confirm').click()
  await expect(page.getByRole('status')).toContainText('Applied')

  // The real write is one mutation and one audit line.
  expect(await fake.mutations()).toHaveLength(1)
  const entries = await audit()
  expect(entries).toHaveLength(before + 1)
  expect(entries[0]).toMatchObject({ user: 'sam', ref: 'web!201', action: 'claim', before: [], after: ['sam'] })
  expect(entries[0].summary).toContain('primary reviewer')

  // The Audit log tab shows it, newest first.
  await openTab(page, 'Audit log')
  await expect(page.getByTestId('audit-row')).toHaveCount(before + 1)
  await expect(page.getByTestId('audit-row').first()).toContainText('web!201')

  // And so does the CLI, reading the same file.
  const state = path.join(process.env.E2E_SANDBOX, 'state')
  const cli = JSON.parse(execFileSync(binary, ['audit', '--n', '1'], {
    env: { ...process.env, XDG_STATE_HOME: state, HOME: path.join(process.env.E2E_SANDBOX, 'home') },
  }).toString())
  expect(cli).toHaveLength(1)
  expect(cli[0]).toMatchObject({ ref: 'web!201', action: 'claim' })
})
