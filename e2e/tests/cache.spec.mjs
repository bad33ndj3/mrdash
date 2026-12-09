// Own fake GitLab and own mrdash: the shared ones (global-setup) already have a snapshot in memory.
import fs from 'node:fs'
import path from 'node:path'
import { test, expect } from '@playwright/test'
import { startFake } from '../fake-gitlab.mjs'
import { makeSandbox, startMrdash } from '../harness.mjs'
import { ME } from '../fixtures.mjs'

const PROJECTS = [
  'acme/api', 'acme/web', 'acme/billing',
  'acme/data', 'acme/infra',
]

let fake, sandbox, mrdash

test.beforeAll(async () => {
  fake = await startFake()
  sandbox = makeSandbox()
  const hourAgo = new Date(Date.now() - 3600e3).toISOString()
  const cached = {
    me: ME, generatedAt: hourAgo, projects: PROJECTS, mergedDays: 30,
    mrs: {
      'api!999': {
        ref: 'api!999', project: PROJECTS[0], id: 'gid://gitlab/MergeRequest/999', iid: '999', title: 'From the cache', url: 'https://example.invalid/999',
        author: ME, draft: false, createdAt: hourAgo, updatedAt: hourAgo, headSha: 'abc', can: {}, openThreads: 0, conflicts: false,
        approvalsLeft: 1, trainEnabled: false, reviewers: [], groups: [], status: { key: 'approval', label: 'Waiting for approval', actors: [] },
      },
    },
    users: {}, views: { mine: ['api!999'], review: [], people: [], topics: [], claimable: [] }, warnings: [],
  }
  fs.mkdirSync(path.dirname(sandbox.cacheFile), { recursive: true })
  fs.writeFileSync(sandbox.cacheFile, JSON.stringify(cached))
  mrdash = await startMrdash(sandbox, fake.url)
})

test.afterAll(async () => {
  await mrdash?.stop()
  await fake?.close()
  const called = sandbox?.glabWasCalled()
  sandbox?.remove()
  expect(called, 'mrdash called glab').toBeFalsy()
})

test('first answer comes from the cache, then a check replaces it', async ({ request }) => {
  const first = await (await request.get(`${mrdash.url}/api/data`)).json()
  expect(first.partial).toBe(false)
  expect(first.mrs['api!999'].title).toBe('From the cache')
  expect(Date.now() - Date.parse(first.generatedAt)).toBeGreaterThan(3000e3) // still the old check time
  expect(first.sync.checkedAt).toBe(first.generatedAt)

  // Refresh (or a page that opens) checks GitLab; this one has too many changes, so it loads in full.
  const checked = await (await request.get(`${mrdash.url}/api/data?poll=1`)).json()
  expect(checked.sync.checking ?? '').toBe('')
  const fresh = await (await request.get(`${mrdash.url}/api/data`)).json()
  expect(fresh.partial).toBe(false)
  expect(fresh.mrs['api!999']).toBeUndefined()
  expect(Object.values(fresh.mrs).length).toBeGreaterThan(5)
  expect(Date.now() - Date.parse(fresh.generatedAt)).toBeLessThan(60e3)

  // The fresh snapshot is written back for the next start.
  await expect.poll(() => JSON.parse(fs.readFileSync(sandbox.cacheFile, 'utf8')).mrs['api!999']).toBeUndefined()
})
