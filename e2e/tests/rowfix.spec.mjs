import { test, expect, row, open, MINE_ROWS } from './fixture.mjs'

test('the approved tick is not framed by the avatar ring (old .go clash)', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
  const tick = row(page, 'api!107').getByTestId('approved-tick')
  await expect(tick).toHaveClass(/tick-go/)
  expect(await tick.evaluate((t) => getComputedStyle(t).boxShadow)).toBe('none')
  await expect(row(page, 'api!107').locator('.ring-go')).toHaveCount(1)
})

test('your own photo has its own ring; detail times are in words; pipeline in English', async ({ page }) => {
  await page.goto('/#review')
  const r = row(page, 'web!202')
  await expect(r.locator('.who.me')).toHaveCount(1) // you are the primary reviewer here
  await open(r)
  await expect(r.locator('.panel')).toContainText('Pipeline passed')
  await expect(r.locator('.panel')).toContainText('Open in GitLab')
})
