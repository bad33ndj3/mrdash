import test from 'node:test'
import assert from 'node:assert/strict'
import { matches } from './filter.js'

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
