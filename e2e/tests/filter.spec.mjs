import { test, expect, row, MINE_ROWS } from './fixture.mjs'

test('status filter chips narrow the list and toggle off again', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
  const chip = (s) => page.locator(`[data-testid=filter][data-status=${s}]`)
  // Chips follow what to do first.
  expect(await page.getByTestId('filter').evaluateAll((cs) => cs.map((c) => c.dataset.status)))
    .toEqual(['ready', 'pipeline_failed', 'threads', 'approval', 'draft'])
  await chip('draft').click()
  await expect(chip('draft')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('mr-row')).toHaveCount(2) // a draft filter shows the drafts unfolded
  await expect(row(page, 'api!102')).toHaveCount(1)
  await chip('draft').click()
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
})

test('search narrows by title, ref or person; repo filter by project', async ({ page }) => {
  await page.goto('/')
  await page.getByTestId('search').fill('data')
  await expect(page.getByTestId('mr-row')).toHaveCount(1)
  await expect(row(page, 'data!401')).toHaveCount(1)
  await page.getByTestId('search').fill('carol') // reviewer of data!401, by username
  await expect(row(page, 'data!401')).toHaveCount(1)
  await page.getByTestId('search').fill('nothing like this')
  await expect(page.getByText('Nothing matches this filter.')).toBeVisible()
  await page.getByTestId('search').fill('')
  await page.getByTestId('repo-filter').selectOption('acme/api')
  await expect(page.getByTestId('mr-row')).toHaveCount(4) // 6 api MRs, 2 drafts folded
  await page.getByTestId('repo-filter').selectOption('')
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
})

test('the empty reviewer slot is the claim button and opens the same dry-run dialog', async ({ page, fake }) => {
  await page.goto('/#claimable')
  const r = row(page, 'web!201')
  await expect(r.getByTestId('claim')).toHaveText(/Claim/)
  await expect(r.getByTestId('status-line')).toHaveText('waiting for Web Team') // the group is named once
  await expect(r.locator('.rowact')).toHaveCount(0) // no extra row under it
  await r.getByTestId('claim').click()
  await expect(page.getByTestId('dialog')).toContainText('primary reviewer for Web Team')
  expect(await fake.mutations()).toEqual([])
  await page.getByRole('button', { name: 'Cancel' }).click()
  expect(await fake.mutations()).toEqual([])
})
