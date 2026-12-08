import { test, expect } from './fixture.mjs'

test('the footer links to the GitHub repo and names the build', async ({ page }) => {
  await page.goto('/')
  const about = page.getByTestId('about')
  await expect(about).toContainText('dev build')
  const star = page.getByTestId('star')
  await expect(star).toHaveAttribute('href', 'https://github.com/bad33ndj3/mrdash')
  await expect(star).toContainText('Star')
})

test('no update notice for a dev build', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('about')).toBeVisible()
  await expect(page.getByTestId('update')).toHaveCount(0)
})

test('an update notice explains how to update', async ({ page }) => {
  await page.route('**/api/version', (r) => r.fulfill({ json: { current: '0.2.0', latest: '0.3.0', update: true, autoUpdate: true, repo: 'https://github.com/bad33ndj3/mrdash', releaseUrl: 'https://github.com/bad33ndj3/mrdash/releases/tag/v0.3.0' } }))
  await page.goto('/')
  const n = page.getByTestId('update')
  await expect(n).toContainText('Update available: v0.3.0')
  await n.locator('summary').click()
  await expect(n).toContainText('within 6 hours')
  await expect(n).toContainText('go install github.com/bad33ndj3/mrdash@v0.3.0')
})
