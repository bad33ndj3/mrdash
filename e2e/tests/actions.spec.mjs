import fs from 'node:fs'
import { test, expect, row, open, openTab, panelButton, topicsFile } from './fixture.mjs'

const WEB = 'acme/web'

test.describe('writes go through the dry-run dialog', () => {
  test('claim: nothing is written until Apply', async ({ page, fake }) => {
    await page.goto('/')
    await openTab(page, 'Up for grabs')
    const r = row(page, 'web!201')
    await open(r)

    // Cancel: the dry run shows the plan and writes nothing.
    await panelButton(r, 'Claim').click()
    const dialog = page.getByTestId('dialog')
    await expect(dialog).toContainText('Sam Visser becomes primary reviewer for Web Team') // names, not usernames
    await expect(dialog.getByTestId('notice')).toContainText('removed reviewers')
    expect(await fake.mutations()).toEqual([])
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    await expect(dialog).toHaveCount(0)
    expect(await fake.mutations()).toEqual([])

    // Confirm: exactly one mutation, and it is the reviewer swap.
    await panelButton(r, 'Claim').click()
    await expect(dialog).toBeVisible()
    expect(await fake.mutations()).toEqual([])
    await page.getByTestId('confirm').click()
    await expect(page.getByRole('status')).toContainText('Applied')
    expect(await fake.mutations()).toEqual([
      { operation: 'mergeRequestSetReviewers', variables: { p: WEB, iid: '201', users: ['sam'] } },
    ])
    // I am now the primary reviewer, so the MR is no longer up for grabs.
    await expect(row(page, 'web!201')).toHaveCount(0)
  })

  test('topic is local: saved in topics.json, nothing to GitLab, not in the audit log', async ({ page, request, fake }) => {
    const auditBefore = (await (await request.get('/api/audit')).json()).length
    await page.goto('/')
    const r = row(page, 'api!107')
    await expect(r.locator('.topic')).toHaveCount(0) // anna's old topic comment is not imported: only your own
    await open(r)
    await r.getByLabel('Topic', { exact: true }).fill('e2e topic')
    await r.getByRole('button', { name: 'Set topic' }).click()
    const dialog = page.getByTestId('dialog')
    await expect(dialog).toContainText('Save on this computer?')
    await expect(dialog.getByTestId('notice')).toContainText('nothing goes to GitLab')
    await page.getByTestId('confirm').click()
    await expect(page.getByRole('status')).toContainText('Applied')
    await expect(r).toContainText('e2e topic')
    const file = JSON.parse(fs.readFileSync(topicsFile, 'utf8'))
    expect(file['acme/api!107']).toBe('e2e topic')
    expect(file['acme/api!101']).toBe('dark mode') // imported once from your old comment
    expect(await fake.mutations()).toEqual([])
    expect((await (await request.get('/api/audit')).json()).length).toBe(auditBefore)

    // A full refresh keeps it: the file is the source, comments are not read again.
    await request.get('/api/data?refresh=1')
    await page.reload()
    await expect(row(page, 'api!107')).toContainText('e2e topic')

    // An empty name removes it.
    await open(row(page, 'api!107'))
    await row(page, 'api!107').getByRole('button', { name: 'Remove topic' }).click()
    await expect(dialog).toContainText('is removed')
    await page.getByTestId('confirm').click()
    await expect(page.getByRole('status')).toContainText('Applied')
    expect(JSON.parse(fs.readFileSync(topicsFile, 'utf8'))['acme/api!107']).toBeUndefined()
    expect(await fake.mutations()).toEqual([])
  })
})
