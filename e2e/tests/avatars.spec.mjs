import { test, expect, row, open, openTab, MINE_ROWS } from './fixture.mjs'

test.beforeEach(async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
})

test('an avatar that loads shows the picture, one that does not falls back to initials', async ({ page }) => {
  const r = row(page, 'api!106')
  await open(r) // the panel lists every reviewer
  const anna = r.locator('.panel [data-testid=avatar][data-initials="AJ"] img').first()
  await expect(anna).toBeVisible()
  await expect.poll(() => anna.evaluate((img) => img.complete && img.naturalWidth > 0)).toBe(true)

  const bob = r.locator('.panel [data-testid=avatar][data-initials="BD"]').first() // avatar URL is a 404
  await expect(bob).toHaveText('BD')
  await expect(bob.locator('img')).toHaveCount(0)

  await openTab(page, 'To review')
  const me = row(page, 'web!202').locator('[data-testid=avatar][data-initials="SV"]').first() // no avatar at all
  await expect(me).toHaveText('SV')
})

test('only a reviewer who approved gets the tick', async ({ page }) => {
  await expect(row(page, 'api!106').getByTestId('approved-tick')).toHaveCount(1) // anna approved, bob did not
  await expect(row(page, 'api!106').locator('[data-initials="AJ"] [data-testid=approved-tick]').first()).toBeVisible()
  await expect(row(page, 'api!107').getByTestId('approved-tick')).toHaveCount(1)
  await expect(row(page, 'api!104').getByTestId('approved-tick')).toHaveCount(0)
  await expect(row(page, 'web!203').getByTestId('approved-tick')).toHaveCount(0)
})
