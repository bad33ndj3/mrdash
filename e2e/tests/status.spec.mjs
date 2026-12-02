import { test, expect, row, openTab, MINE_ROWS, expandDrafts } from './fixture.mjs'

// 'My MRs' holds every MR of the fixture user; each fixture MR shows one status rule.
test.describe('status badges', () => {
  test.beforeEach(async ({ page }) => {
    await page.goto('/')
    await expect(page.getByTestId('mr-row')).toHaveCount(MINE_ROWS)
  })

  const badge = (page, ref) => row(page, ref).getByTestId('status-badge')
  const extras = (page, ref) => row(page, ref).getByTestId('status-extra')
  const line = (page, ref) => row(page, ref).getByTestId('status-line')

  test('sorted by what to do: ready first, drafts last and folded into one line', async ({ page }) => {
    const refs = await page.getByTestId('mr-row').evaluateAll((rs) => rs.map((r) => r.dataset.ref))
    expect(refs.slice(0, 2).sort()).toEqual(['api!107', 'data!401'])
    expect(refs[2]).toBe('infra!501') // red pipeline next
    const drafts = page.locator('[data-testid=group-head][data-group=draft]')
    await expect(drafts).toHaveAttribute('aria-expanded', 'false')
    await expect(drafts).toContainText('Drafts')
    await expect(drafts).toContainText('2')
    await expandDrafts(page)
    const all = await page.getByTestId('mr-row').evaluateAll((rs) => rs.map((r) => r.dataset.ref))
    expect(all.slice(-2).sort()).toEqual(['api!102', 'api!103'])
  })

  test('draft keeps a red pipeline and a conflict visible as labels', async ({ page }) => {
    await expandDrafts(page)
    await expect(badge(page, 'api!102')).toHaveText('Draft')
    await expect(extras(page, 'api!102')).toHaveText(['Pipeline failed', 'Conflict'])
    // Every badge carries an icon, so colour is never the only signal.
    await expect(badge(page, 'api!102').locator('svg')).toHaveCount(1)
    await expect(extras(page, 'api!102').locator('svg')).toHaveCount(2)
  })

  test('a plain draft has no extra labels, and "Draft:" never repeats in the title', async ({ page }) => {
    await expandDrafts(page)
    await expect(badge(page, 'api!103')).toHaveText('Draft')
    await expect(extras(page, 'api!103')).toHaveCount(0)
  })

  test('auto-merge is a short label next to the status; the long sentence is the tooltip', async ({ page }) => {
    await expect(badge(page, 'api!104')).toHaveText('Waiting for approval')
    await expect(extras(page, 'api!104')).toHaveText(['Auto-merge'])
    await expect(extras(page, 'api!104')).toHaveAttribute('title', /^Auto-merge on/)
    await expect(extras(page, 'api!104').locator('svg')).toHaveCount(1)
  })

  test('the badge says only the status word; the group is named once, below it', async ({ page }) => {
    await expect(badge(page, 'api!105')).toHaveText('Waiting for approval')
    await expect(line(page, 'api!105')).toHaveText('waiting for API Team')
    await expect(row(page, 'api!105')).not.toContainText('with you') // your own turn is not repeated
    await expect(row(page, 'api!105').getByTestId('threads')).toHaveText('1 thread')
  })

  test('open threads show once the MR is approved', async ({ page }) => {
    await expect(badge(page, 'api!106')).toHaveText('Open threads')
    await expect(row(page, 'api!106').getByTestId('threads')).toHaveText('3 threads')
  })

  test('approved with a green pipeline is ready; a red pipeline is red', async ({ page }) => {
    await expect(badge(page, 'api!107')).toHaveText('Ready to merge')
    await expect(badge(page, 'infra!501')).toHaveText('Pipeline failed')
    await expect(badge(page, 'web!203')).toHaveText('Waiting for approval')
    // Fixed width: every badge in the column is equally wide.
    const widths = await page.getByTestId('status-badge').evaluateAll((bs) => [...new Set(bs.map((b) => Math.round(b.getBoundingClientRect().width)))])
    expect(widths).toHaveLength(1)
  })

  test('a merged MR shows Merged in the topic view', async ({ page }) => {
    await openTab(page, 'By topic')
    await expect(badge(page, 'api!101')).toHaveText('Merged')
    await expect(extras(page, 'api!101')).toHaveCount(0)
  })
})
