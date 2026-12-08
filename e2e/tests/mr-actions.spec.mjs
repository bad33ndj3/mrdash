import { test, expect, row, open, expandDrafts } from './fixture.mjs'

const P = { api: 'acme/api', infra: 'acme/infra', data: 'acme/data' }
const actions = (r) => r.getByTestId('mr-action').evaluateAll((bs) => bs.map((b) => b.dataset.action))

// Each MR action: shown only where GitLab allows it, a dry run first, then exactly one write.
async function dryRunThenConfirm(page, fake, r, action, expectText) {
  const before = (await fake.mutations()).length
  await r.locator(`[data-testid=mr-action][data-action=${action}]`).click()
  const dialog = page.getByTestId('dialog')
  await expect(dialog).toContainText(expectText)
  await expect(dialog.getByTestId('notice')).not.toBeEmpty() // who GitLab mails
  expect(await fake.mutations()).toHaveLength(before) // the dry run wrote nothing
  await page.getByTestId('confirm').click()
  await expect(page.getByRole('status')).toContainText('Applied')
  return fake.mutations()
}

test('only possible actions are offered', async ({ page }) => {
  await page.goto('/')
  const r107 = row(page, 'api!107')
  await open(r107)
  expect(await actions(r107)).toEqual(['merge_train', 'draft']) // ready in a merge-train project: no direct merge
  const r106 = row(page, 'api!106')
  await open(r106)
  expect(await actions(r106)).toEqual(['automerge_on', 'draft']) // open threads: no merge yet
  await expect(r106.locator('.panel a', { hasText: 'Open in GitLab' }).first()).toHaveAttribute('href', /merge_requests\/106$/)
})

test('Mergen (non-train project) sends mergeRequestAccept with the head sha and no strategy', async ({ page, fake }) => {
  await page.goto('/')
  const r = row(page, 'data!401')
  await open(r)
  expect(await actions(r)).toEqual(['merge', 'draft'])
  await expect.poll(() => dryRunThenConfirm(page, fake, r, 'merge', 'will be merged')).toEqual([
    { operation: 'mergeRequestAccept', variables: { p: P.data, iid: '401', sha: 'sha-401' } },
  ])
  await expect(page.getByTestId('dialog')).toHaveCount(0)
  await expect(row(page, 'data!401')).toHaveCount(0) // merged: gone from My MRs
})

test('Add to merge train uses strategy MERGE_TRAIN', async ({ page, fake }) => {
  await page.goto('/')
  const muts = await dryRunThenConfirm(page, fake, (await open(row(page, 'api!107')), row(page, 'api!107')), 'merge_train', 'joins the merge train')
  expect(muts).toEqual([{ operation: 'mergeRequestAccept', variables: { p: P.api, iid: '107', sha: 'sha-107', strategy: 'MERGE_TRAIN' } }])
  await expect(row(page, 'api!107').getByTestId('status-badge')).toHaveText('In merge train')
})

test('auto-merge off is a REST call; on uses the train strategy in a train project', async ({ page, fake }) => {
  await page.goto('/')
  const r104 = row(page, 'api!104')
  await open(r104)
  expect(await actions(r104)).toEqual(['automerge_off', 'draft'])
  const off = await dryRunThenConfirm(page, fake, r104, 'automerge_off', 'auto-merge of api!104 goes off')
  expect(off).toEqual([{ operation: 'REST', method: 'POST', path: 'projects/acme%2Fapi/merge_requests/104/cancel_auto_merge' }])
  await expect(row(page, 'api!104').getByTestId('status-extra')).toHaveCount(0)

  const r106 = row(page, 'api!106')
  await open(r106)
  const on = await dryRunThenConfirm(page, fake, r106, 'automerge_on', 'auto-merge on')
  expect(on[1]).toEqual({ operation: 'mergeRequestAccept', variables: { p: P.api, iid: '106', sha: 'sha-106', strategy: 'ADD_TO_MERGE_TRAIN_WHEN_CHECKS_PASS' } })
})

test('retry restarts the failed jobs of the head pipeline', async ({ page, fake }) => {
  await page.goto('/')
  const r = row(page, 'infra!501')
  await open(r)
  expect(await actions(r)).toContain('retry')
  const muts = await dryRunThenConfirm(page, fake, r, 'retry', 'failed jobs')
  expect(muts).toEqual([{ operation: 'pipelineRetry', variables: { id: 'gid://gitlab/Ci::Pipeline/501' } }])
})

test('rebase is offered when the branch is behind, and is a REST PUT', async ({ page, fake }) => {
  await page.goto('/')
  const r = row(page, 'api!105')
  await open(r)
  expect(await actions(r)).toEqual(['automerge_on', 'rebase', 'draft'])
  const muts = await dryRunThenConfirm(page, fake, r, 'rebase', 'rebase')
  expect(muts).toEqual([{ operation: 'REST', method: 'PUT', path: 'projects/acme%2Fapi/merge_requests/105/rebase' }])
})

test('draft to ready, only on your own MR', async ({ page, fake }) => {
  await page.goto('/')
  await expandDrafts(page)
  const r = row(page, 'api!103')
  await open(r)
  expect(await actions(r)).toContain('ready')
  const muts = await dryRunThenConfirm(page, fake, r, 'ready', 'from draft to ready')
  expect(muts).toEqual([{ operation: 'mergeRequestSetDraft', variables: { p: P.api, iid: '103', draft: false } }])
  // Someone else's MR never offers it (the server refuses too).
  const res = await page.request.post('/api/action', { data: { action: 'ready', ref: 'web!201', dryRun: true } })
  expect(res.ok()).toBe(false)
})

test('back to draft, only on your own open MR, also in bulk', async ({ page, fake }) => {
  await page.goto('/')
  const r = row(page, 'api!105')
  await open(r)
  const muts = await dryRunThenConfirm(page, fake, r, 'draft', 'goes back to draft')
  expect(muts).toEqual([{ operation: 'mergeRequestSetDraft', variables: { p: P.api, iid: '105', draft: true } }])
  await expandDrafts(page)
  await expect(row(page, 'api!105').getByTestId('status-badge')).toContainText('Draft')
  const res = await page.request.post('/api/action', { data: { action: 'draft', ref: 'web!201', dryRun: true } })
  expect(res.ok()).toBe(false) // someone else's MR

  // Bulk: a draft is skipped, an open MR goes to draft.
  await row(page, 'api!103').getByTestId('select-mr').click({ force: true })
  await row(page, 'api!106').getByTestId('select-mr').click({ force: true })
  await page.getByTestId('bulk-draft').click()
  await expect(page.getByTestId('bulk-plans')).toContainText('api!106')
  await expect(page.getByTestId('bulk-skipped')).toContainText('api!103')
  await page.getByTestId('confirm').click()
  await expect(page.getByRole('status')).toContainText('Applied to 1 MRs')
  expect((await fake.mutations()).at(-1)).toEqual({ operation: 'mergeRequestSetDraft', variables: { p: P.api, iid: '106', draft: true } })
})

test('a push between the dry run and Apply refuses the merge and asks again with the new plan', async ({ page, request, fake }) => {
  await page.goto('/')
  const r = row(page, 'data!401')
  await open(r)
  await r.locator('[data-testid=mr-action][data-action=merge]').click()
  await expect(page.getByTestId('dialog')).toContainText('will be merged') // the dry run is in
  await request.post(`${process.env.FAKE_URL}/__push?ref=${P.data}!401`)
  await page.getByTestId('confirm').click()
  await expect(page.getByTestId('changed')).toContainText('changed in GitLab since you looked')
  expect(await fake.mutations()).toEqual([])
  await page.getByTestId('confirm').click() // the new plan carries the new sha
  await expect(page.getByRole('status')).toContainText('Applied')
  expect((await fake.mutations()).map((m) => m.operation)).toEqual(['mergeRequestAccept'])
})

test('every GitLab plan has a guard; a stale one is refused with 409 and the fresh plan', async ({ page, request, fake }) => {
  const dry = await (await request.post('/api/action', { data: { action: 'draft', ref: 'api!106', dryRun: true } })).json()
  expect(dry.plan.guard).toMatch(/^w:/)
  const res = await request.post('/api/action', { data: { action: 'draft', ref: 'api!106', guard: 'w:stale' } })
  expect(res.status()).toBe(409)
  const body = await res.json()
  expect(body.plan.guard).toBe(dry.plan.guard)
  expect(await fake.mutations()).toEqual([])
})

test('the server refuses a merge the MR cannot do, without writing', async ({ request, fake }) => {
  const res = await request.post('/api/action', { data: { action: 'merge', ref: 'api!106' } })
  expect(res.ok()).toBe(false)
  expect(await fake.mutations()).toEqual([])
})
