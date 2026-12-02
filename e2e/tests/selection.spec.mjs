import { test, expect, row, openTab, MINE_ROWS } from './fixture.mjs'

const box = (page, ref) => row(page, ref).getByTestId('select-mr')
const bar = (page) => page.getByTestId('action-bar')

test.beforeEach(async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
})

test('checkboxes stay quiet until hover; click, shift-click range, kept across tabs, cleared', async ({ page }) => {
  const opacity = (ref) => box(page, ref).evaluate((b) => getComputedStyle(b.closest('.pick')).opacity)
  await page.mouse.move(0, 0)
  await expect.poll(() => opacity('api!107')).toBe('0')
  await expect(bar(page)).toHaveCount(0)
  await box(page, 'api!107').click({ force: true })
  await expect(bar(page)).toContainText('1 selected')
  await expect(box(page, 'api!107')).toBeChecked() // the box shows the selection
  // Shift-click selects the range in the visible order: 107, 401, 501, 106.
  await box(page, 'api!106').click({ force: true, modifiers: ['Shift'] })
  await expect(bar(page)).toContainText('4 selected')
  await expect(box(page, 'infra!501')).toBeChecked()
  // Once something is selected every checkbox shows.
  await page.mouse.move(0, 0)
  await expect.poll(() => opacity('web!203')).toBe('1')
  await openTab(page, 'To review')
  await openTab(page, 'My MRs')
  await expect(bar(page)).toContainText('4 selected')
  await expect(bar(page).getByRole('button', { name: 'Merge', exact: true })).toHaveCount(0) // never a bulk merge
  await page.getByTestId('clear-selection').click()
  await expect(bar(page)).toHaveCount(0)
})

test('select all in a group selects the whole group', async ({ page }) => {
  await page.getByTestId('groupby').selectOption('repo')
  const api = page.locator('section.group').filter({ has: page.getByTestId('group-head').filter({ hasText: 'api' }) })
  await api.getByTestId('select-group').click({ force: true })
  await expect(bar(page)).toContainText('6 selected') // drafts in the group too
  await api.getByTestId('select-group').click({ force: true })
  await expect(bar(page)).toHaveCount(0)
})

test('bulk retry: one dry-run dialog, MRs where it cannot are skipped and named, one write per MR', async ({ page, request, fake }) => {
  const auditBefore = (await (await request.get('/api/audit')).json()).length
  await box(page, 'infra!501').click({ force: true })
  await box(page, 'api!107').click({ force: true })
  await page.getByTestId('bulk-retry').click()
  const dialog = page.getByTestId('dialog')
  await expect(dialog.getByTestId('bulk-plans')).toContainText('infra!501')
  await expect(dialog.getByTestId('bulk-skipped')).toContainText('api!107')
  expect(await fake.mutations()).toEqual([])
  await page.getByTestId('confirm').click()
  await expect(page.getByRole('status')).toContainText("Applied to 1 MRs")
  expect(await fake.mutations()).toEqual([{ operation: 'pipelineRetry', variables: { id: 'gid://gitlab/Ci::Pipeline/501' } }])
  const audit = await (await request.get('/api/audit')).json()
  expect(audit.length).toBe(auditBefore + 1)
  expect(audit[0]).toMatchObject({ ref: 'infra!501', action: 'retry' })
})

test('bulk topic is local: no GitLab write', async ({ page, fake }) => {
  await box(page, 'api!104').click({ force: true })
  await box(page, 'api!105').click({ force: true })
  await page.getByTestId('bulk-topic').fill('Bulk topic')
  await bar(page).getByRole('button', { name: 'Set' }).click()
  await expect(page.getByTestId('dialog').getByTestId('bulk-plans').locator('li')).toHaveCount(2)
  await page.getByTestId('confirm').click()
  await expect(page.getByRole('status')).toContainText("Applied to 2 MRs")
  expect(await fake.mutations()).toEqual([])
  await expect(row(page, 'api!104')).toContainText('Bulk topic')
  await expect(bar(page)).toHaveCount(0) // a clean run clears the selection
})

test('bulk copy puts the selection on the clipboard, per status', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await box(page, 'api!107').click({ force: true })
  await box(page, 'infra!501').click({ force: true })
  await page.getByTestId('bulk-copy').click()
  await expect(page.getByTestId('bulk-copy')).toHaveText('Copied')
  const text = await page.evaluate(() => navigator.clipboard.readText())
  expect(text).toMatch(/^Ready to merge\n- https:\/\/\S+\/107 - Ready to merge\n\nPipeline failed\n- https:\/\/\S+\/501 - Deploy job with failed pipeline\n$/)
})
