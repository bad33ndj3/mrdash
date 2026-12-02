import test from 'node:test'
import assert from 'node:assert/strict'
import { matches, activeRepos, repoLabel, toggleRepo } from './filter.js'

const mr = { title: 'UI: theme switcher', ref: 'api!12', topic: 'Dark mode', author: 'anna', reviewers: [{ username: 'bob' }] }

test('every word must match title, ref, topic or a person', () => {
  assert.equal(matches(mr, ''), true)
  assert.equal(matches(mr, 'theme'), true)
  assert.equal(matches(mr, 'API!12'), true)
  assert.equal(matches(mr, 'dark bob'), true)
  assert.equal(matches(mr, 'Bob de Vries', (u) => (u === 'bob' ? 'Bob de Vries' : u)), true)
  assert.equal(matches(mr, 'theme carol'), false)
})

test('safeUrl keeps http(s) links from GitLab and drops anything else', async () => {
  const { safeUrl } = await import('./lib.js')
  assert.equal(safeUrl('https://gitlab.com/a/-/merge_requests/1'), 'https://gitlab.com/a/-/merge_requests/1')
  assert.equal(safeUrl('javascript:alert(1)'), undefined)
  assert.equal(safeUrl('data:text/html,x'), undefined)
  assert.equal(safeUrl(undefined), undefined)
})

const all = ['acme/api', 'acme/data', 'acme/web', 'acme/infra']

test('repo selection: stale or complete means all, label stays short', () => {
  assert.deepEqual(activeRepos([], all), [])
  assert.deepEqual(activeRepos(['gone/x'], all), [])
  assert.deepEqual(activeRepos(['acme/api', 'gone/x'], all), ['acme/api'])
  assert.deepEqual(activeRepos(all, all), [])
  assert.equal(repoLabel([]), 'All repos')
  assert.equal(repoLabel(['acme/api']), 'api')
  assert.equal(repoLabel(['acme/api', 'acme/web']), 'api, web')
  assert.equal(repoLabel(['acme/api', 'acme/web', 'acme/data']), '3 repos')
})

test('toggling a repo adds, removes and never ends empty', () => {
  assert.deepEqual(toggleRepo([], all, 'acme/api'), ['acme/data', 'acme/web', 'acme/infra']) // from "all": untick one
  assert.deepEqual(toggleRepo(['acme/api'], all, 'acme/web'), ['acme/api', 'acme/web'])
  assert.deepEqual(toggleRepo(['acme/api', 'acme/web'], all, 'acme/web'), ['acme/api'])
  assert.deepEqual(toggleRepo(['acme/api'], all, 'acme/api'), ['acme/api'])
  assert.deepEqual(toggleRepo(['acme/api', 'acme/web', 'acme/data'], all, 'acme/infra'), []) // all ticked = all
})
