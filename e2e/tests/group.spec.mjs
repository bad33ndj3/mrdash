import { test, expect, row, MINE_ROWS } from './fixture.mjs'

// Group headers as [label, count], read from their own spans (the header also shows a status tally).
const heads = (page) => page.getByTestId('group-head').evaluateAll((hs) => hs.map((h) => [h.querySelector('.gl').textContent, Number(h.querySelector('.gn').textContent)]))
const section = (page, label) =>
  page.locator('section.group').filter({ has: page.getByTestId('group-head').filter({ hasText: label }) })

test.beforeEach(async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
})

test('no grouping by default: only the folded Drafts line', async ({ page }) => {
  await expect(page.getByTestId('groupby')).toHaveValue('none')
  expect(await heads(page)).toEqual([['Drafts', 2]])
})

// MR 203 has two reviewers, so group by reviewer lists it twice.
const expected = {
  author: [['Sam Visser', 9]],
  reviewer: [['Anna Jansen', 4], ['Bob de Vries', 3], ['Carol Peters', 1], ['No reviewer', 3]],
  repo: [['api', 6], ['data', 1], ['infra', 1], ['web', 1]],
  topic: [['dark mode', 1], ['No topic', 8]],
  // What to do first; drafts last.
  status: [['Ready to merge', 2], ['Pipeline failed', 1], ['Open threads', 1], ['Waiting for approval', 3], ['Draft', 2]],
}
for (const [by, groups] of Object.entries(expected)) {
  test(`group by ${by}: header shows name and count`, async ({ page }) => {
    await page.getByTestId('groupby').selectOption(by)
    await expect.poll(() => heads(page)).toEqual(groups)
    await page.getByTestId('groupby').selectOption('none')
    await expect.poll(() => heads(page)).toEqual([['Drafts', 2]])
  })
}

test('by status, Draft and Waiting for approval start folded on My MRs', async ({ page }) => {
  await page.getByTestId('groupby').selectOption('status')
  const head = (k) => page.locator(`[data-testid=group-head][data-group=${k}]`)
  await expect(head('draft')).toHaveAttribute('aria-expanded', 'false')
  await expect(head('approval')).toHaveAttribute('aria-expanded', 'false')
  await expect(head('ready')).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByTestId('mr-row')).toHaveCount(4) // 2 ready, 1 red, 1 threads
  await head('approval').click() // a folded-by-default group can be opened, and stays open
  await expect(head('approval')).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByTestId('mr-row')).toHaveCount(7)
})

test('a folded group header still says what is inside: count plus a status tally', async ({ page }) => {
  await page.getByTestId('groupby').selectOption('repo')
  const api = page.getByTestId('group-head').filter({ hasText: 'api' })
  await api.click()
  await expect(api).toHaveAttribute('aria-expanded', 'false')
  await expect(api.locator('.gt [title="1 ready to merge"]')).toHaveCount(1)
  await expect(api.locator('.gt [title="2 draft"]')).toHaveCount(1)
})

test('a two-reviewer MR sits under both reviewers', async ({ page }) => {
  await page.getByTestId('groupby').selectOption('reviewer')
  await expect(row(section(page, 'Anna Jansen'), 'web!203')).toHaveCount(1)
  await expect(row(section(page, 'Bob de Vries'), 'web!203')).toHaveCount(1)
  await expect(row(section(page, 'No reviewer'), 'web!203')).toHaveCount(0)
})

test('collapse and expand a group', async ({ page }) => {
  await page.getByTestId('groupby').selectOption('reviewer')
  const head = page.getByTestId('group-head').filter({ hasText: 'Anna Jansen' })
  const rows = section(page, 'Anna Jansen').getByTestId('mr-row')
  await expect(rows).toHaveCount(4)

  await head.click()
  await expect(head).toHaveAttribute('aria-expanded', 'false')
  await expect(rows).toHaveCount(0)
  await expect(head.locator('.gn')).toHaveText('4') // the count stays visible
  await expect(page.getByTestId('mr-row').filter({ visible: true })).not.toHaveCount(0) // other groups stay open

  await head.click()
  await expect(head).toHaveAttribute('aria-expanded', 'true')
  await expect(rows).toHaveCount(4)
})
