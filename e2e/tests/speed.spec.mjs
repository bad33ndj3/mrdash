import { test, expect, row, open, MINE_ROWS } from './fixture.mjs'

// GitLab is slow (every answer waits SLOW ms); the page must not be.
const SLOW = 800
const slow = (request, ms = SLOW) => request.post(`${process.env.FAKE_URL}/__delay?ms=${ms}`)
const action = (r, a) => r.locator(`[data-testid=mr-action][data-action=${a}]`)

test('the dialog opens at once and the dry run fills it; Apply closes it at once and the row shows the write', async ({ page, request, fake }) => {
  await page.goto('/')
  const r = row(page, 'api!106')
  await open(r)
  await slow(request)

  let t = Date.now()
  await action(r, 'automerge_on').click()
  await expect(page.getByTestId('dialog')).toContainText('auto-merge on') // planned from the local snapshot
  expect(Date.now() - t).toBeLessThan(300)
  await action(r, 'automerge_on').dispatchEvent('click') // a double click opens no second dialog
  await expect(page.getByTestId('dialog')).toHaveCount(1)

  t = Date.now()
  await page.getByTestId('confirm').click()
  await expect(page.getByTestId('dialog')).toHaveCount(0)
  await expect(r.getByTestId('working')).toContainText('Turning auto-merge on')
  expect(Date.now() - t).toBeLessThan(300)
  await expect(action(r, 'automerge_on')).toHaveCount(0) // optimistic: the button is gone before GitLab answers
  await expect(action(r, 'automerge_off')).toBeVisible()

  await expect(r.getByTestId('working')).toHaveCount(0, { timeout: 10000 })
  await expect(page.getByRole('status')).toContainText('Applied')
  expect((await fake.mutations()).map((m) => m.operation)).toEqual(['mergeRequestAccept'])
})

test('a refused write puts the row back and says why', async ({ page, request, fake }) => {
  await page.goto('/')
  const r = row(page, 'data!401')
  await open(r)
  await action(r, 'merge').click()
  await expect(page.getByTestId('dialog')).toContainText('will be merged')
  await request.post(`${process.env.FAKE_URL}/__push?ref=acme/data!401`)
  await slow(request, 400)
  await page.getByTestId('confirm').click()
  await expect(action(r, 'merge')).toHaveCount(0) // optimistic
  await expect(page.getByTestId('changed')).toBeVisible({ timeout: 10000 }) // asks again with the new plan
  await page.getByRole('button', { name: 'Cancel' }).click()
  await expect(action(r, 'merge')).toBeVisible() // back as it was
  await expect(r.getByTestId('working')).toHaveCount(0)
  expect(await fake.mutations()).toEqual([])
})

test('bulk shows progress per MR', async ({ page, request }) => {
  await page.goto('/')
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
  for (const ref of ['api!104', 'api!105']) await row(page, ref).getByTestId('select-mr').click({ force: true })
  await slow(request, 500)
  await page.getByTestId('bulk-topic').fill('Fast topic')
  await page.getByTestId('action-bar').getByRole('button', { name: 'Set' }).click()
  await expect(page.getByTestId('bulk-plans').locator('li')).toHaveCount(2)
  await page.getByTestId('confirm').click()
  const progress = page.getByTestId('bulk-progress')
  await expect(progress.locator('li')).toHaveCount(2)
  // A topic write is local, so on a fast machine "busy" can be over before we look: busy or done.
  await expect(progress.locator('li[data-state=busy], li[data-state=done]').first()).toBeVisible()
  await expect(progress.locator('li[data-state=done]')).toHaveCount(2, { timeout: 15000 })
  await expect(progress).toContainText('2 of 2')
  await expect(row(page, 'api!104')).toContainText('Fast topic')
})
