import test from 'node:test'
import assert from 'node:assert/strict'
import { groupMRs, toggled, collapseKey, isShut, splitDrafts } from './group.js'

const mr = (ref, o = {}) => ({
  ref, author: 'anna', project: 'acme/api', reviewers: [], topic: '',
  status: { key: 'approval', label: 'Waiting for approval', rank: 6 }, ...o,
})
const rev = (...u) => u.map((username) => ({ username }))

test('a reviewer with two MRs and an MR with two reviewers', () => {
  const a = mr('a', { reviewers: rev('bob', 'cas') })
  const b = mr('b', { reviewers: rev('cas') })
  const c = mr('c')
  const g = groupMRs([a, b, c], 'reviewer')
  assert.deepEqual(g.map((x) => [x.label, x.mrs.map((m) => m.ref)]), [
    ['bob', ['a']], ['cas', ['a', 'b']], ['No reviewer', ['c']],
  ])
})

test('status groups follow what to do first (drafts last), topic puts "No topic" last', () => {
  const g = groupMRs([
    mr('b', { status: { key: 'draft', label: 'Draft', rank: 1 } }),
    mr('a', { status: { key: 'threads', label: 'Open threads', rank: 7 } }),
    mr('c', { status: { key: 'ready', label: 'Ready to merge', rank: 3 } }),
  ], 'status')
  assert.deepEqual(g.map((x) => x.key), ['ready', 'threads', 'draft'])
  const t = groupMRs([mr('a'), mr('b', { topic: 'zon' }), mr('c', { topic: 'auto' })], 'topic')
  assert.deepEqual(t.map((x) => x.label), ['auto', 'zon', 'No topic'])
})

test('repo and author use short names; none keeps one flat list', () => {
  assert.equal(groupMRs([mr('a')], 'repo')[0].label, 'api')
  assert.equal(groupMRs([mr('a')], 'author', () => 'Anna')[0].label, 'Anna')
  assert.equal(groupMRs([mr('a'), mr('b')], 'none').length, 1)
})

test('collapse toggles per group-by', () => {
  let c = toggled([], 'status', 'draft')
  assert.deepEqual(c, [collapseKey('status', 'draft')])
  assert.deepEqual(toggled(c, 'status', 'draft'), [])
  assert.deepEqual(toggled(c, 'repo', 'draft'), ['status:draft', 'repo:draft'])
})

test("drafts and Waiting for approval (My MRs) start folded; a toggle flips the default", () => {
  assert.equal(isShut([], 'mine', 'status', 'draft'), true)
  assert.equal(isShut([], 'mine', 'status', 'approval'), true)
  assert.equal(isShut([], 'review', 'status', 'approval'), false) // in Te reviewen it is your turn
  assert.equal(isShut([], 'mine', 'none', 'draft'), true)
  assert.equal(isShut(['status:draft'], 'mine', 'status', 'draft'), false)
  assert.equal(isShut([], 'mine', 'repo', 'x'), false)
  const s = splitDrafts([mr('a'), mr('b', { status: { key: 'draft' } })])
  assert.deepEqual([s.work.map((m) => m.ref), s.drafts.map((m) => m.ref)], [['a'], ['b']])
})
