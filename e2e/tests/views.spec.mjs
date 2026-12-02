import { test, expect, row, openTab } from './fixture.mjs'

test('By person: group a person\'s MRs, and hand one over from there (dry run)', async ({ page, fake }) => {
  await page.goto('/')
  await openTab(page, 'By person')
  const anna = page.locator('[data-testid=person][data-user=anna]')
  await expect(anna.getByTestId('person-mr').first()).toBeVisible()
  await page.getByTestId('groupby-people').selectOption('status')
  await expect(anna.getByTestId('person-group').first()).toBeVisible()
  expect(await anna.getByTestId('person-group').allTextContents()).toContain('Open threads 1')

  await anna.locator('[data-testid=person-mr][data-ref="api!106"]').getByTestId('person-handover').selectOption('carol')
  const dialog = page.getByTestId('dialog')
  await expect(dialog).toContainText('Anna Jansen to Carol Peters')
  expect(await fake.mutations()).toEqual([])
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  expect(await fake.mutations()).toEqual([])
})

test('By topic: group inside each topic, search, and your MRs without a topic at the end', async ({ page }) => {
  await page.goto('/')
  await openTab(page, 'By topic')
  const topic = page.locator('[data-testid=topic][data-topic="dark mode"]')
  await expect(topic.getByTestId('mr-row')).toHaveCount(2) // merged 101 and open 501
  await page.getByTestId('groupby-topics').selectOption('status')
  await expect(topic.getByTestId('group-head')).toHaveCount(2)

  const none = page.getByTestId('no-topic')
  await expect(none).toContainText('Without topic')
  await expect(none).toContainText("8 of your open MRs")
  await expect(none.getByTestId('mr-row')).toHaveCount(0) // folded by default
  await none.getByRole('button', { name: /Without topic/ }).click()
  await expect(none.getByTestId('group-head').first()).toBeVisible()

  await page.getByTestId('topic-search').fill('does not exist')
  await expect(page.getByTestId('topic')).toHaveCount(0)
  await page.getByTestId('topic-search').fill('dark')
  await expect(page.getByTestId('topic')).toHaveCount(1)
})
