import { test, expect, row, open, MINE_ROWS } from './fixture.mjs'

const MR = 'https://gitlab.example/acme/api/-/merge_requests'

test.beforeEach(async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
})

test('the row shows a speech bubble with the number of open threads; resolved ones do not count', async ({ page }) => {
  await expect(row(page, 'api!106').getByTestId('threads')).toHaveText('3 threads') // carol's is resolved
  await expect(row(page, 'api!106').getByTestId('threads').locator('svg')).toHaveCount(1)
  await expect(row(page, 'api!107').getByTestId('threads')).toHaveCount(0)
})

test('the panel counts threads per person and lists each with its author and a GitLab link', async ({ page }) => {
  const r = row(page, 'api!106')
  await expect(r.getByTestId('thread-item')).toHaveCount(0) // closed panel
  await open(r)
  await expect(r.getByTestId('thread-count')).toHaveCount(2)
  await expect(r.locator('[data-testid=thread-count][data-author=anna] b')).toHaveText('2')
  await expect(r.locator('[data-testid=thread-count][data-author=bob] b')).toHaveText('1')
  await expect(r.locator('[data-testid=thread-count][data-author=carol]')).toHaveCount(0)
  const items = r.getByTestId('thread-item')
  await expect(items).toHaveCount(3)
  await expect(items.nth(0)).toContainText('Anna Jansen')
  await expect(items.nth(0)).toContainText('Rename this function')
  await expect(items.nth(2)).toContainText('Bob de Vries')
  await expect(items.nth(2)).toContainText('Do not log this at info')
  expect(await items.locator('a').evaluateAll((as) => as.map((a) => a.href))).toEqual([
    `${MR}/106#note_1060`, `${MR}/106#note_1061`, `${MR}/106#note_1062`,
  ])
})
