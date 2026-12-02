import { test, expect } from './fixture.mjs'

// The header never scrolls, at desktop and phone widths: what does not fit wraps.
for (const width of [1440, 1280, 1024, 390]) {
  test(`header does not scroll at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    await page.goto('/')
    await expect(page.getByTestId('mr-row').first()).toBeVisible()
    const m = await page.evaluate(() => {
      const box = (el) => ({ sw: el.scrollWidth, cw: el.clientWidth, sh: el.scrollHeight, ch: el.clientHeight })
      return { header: box(document.querySelector('header')), nav: box(document.querySelector('header nav')), pageW: document.documentElement.scrollWidth }
    })
    for (const k of ['header', 'nav']) {
      expect(m[k].sw, `${k} scrollWidth`).toBeLessThanOrEqual(m[k].cw)
      expect(m[k].sh, `${k} scrollHeight`).toBeLessThanOrEqual(m[k].ch)
    }
    expect(m.pageW, 'no horizontal page scroll').toBeLessThanOrEqual(width)
    await expect(page.locator('header .logo')).toBeVisible()
  })
}
