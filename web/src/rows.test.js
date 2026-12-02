import test from 'node:test'
import assert from 'node:assert/strict'
import { reviewerSlots, rulesApproved, statusCounts, whenRel } from './rows.js'

const g = (name, o = {}) => ({ name, type: 'CODE_OWNER', approved: false, approvedBy: [], assigned: [], ...o })

test('one avatar per group, tick when approved, +n for the rest, empty slot without primary', () => {
  const mr = { groups: [
    g('a', { primary: 'bob', assigned: ['bob'] }),
    g('b', { approved: true, approvedBy: ['cas'], primary: 'cas', assigned: ['cas'] }),
    g('c', { assigned: ['x', 'y', 'z'] }),
    g('QA', { type: 'REGULAR', assigned: ['q'] }),
  ] }
  const { slots, more } = reviewerSlots(mr)
  assert.deepEqual(slots.map((s) => [s.user, s.approved]), [['bob', false], ['cas', true], ['', false]])
  assert.equal(more, 3)
})

test('same person in two groups is one slot', () => {
  const { slots } = reviewerSlots({ groups: [g('a', { primary: 'bob', assigned: ['bob'] }), g('b', { primary: 'bob', assigned: ['bob'] })] })
  assert.equal(slots.length, 1)
  assert.deepEqual(slots[0].groups, ['a', 'b'])
})

test('rules and counts', () => {
  assert.deepEqual(rulesApproved({ groups: [g('a', { approved: true }), g('b')] }), { done: 1, total: 2 })
  assert.deepEqual(statusCounts([{ status: { key: 'draft' } }, { status: { key: 'draft' } }, { status: { key: 'ready' } }]), { draft: 2, ready: 1 })
})

test('whenRel', () => {
  const now = new Date(2026, 11, 1, 16, 0)
  assert.match(whenRel(new Date(2026, 11, 1, 9, 5).toISOString(), now), /^today/)
  assert.match(whenRel(new Date(2026, 10, 30, 9, 5).toISOString(), now), /^yesterday/)
})

import { statusLine, extraLabel } from './rows.js'
import { groupLabel, cleanTitle, withNames } from './lib.js'

const st = (key, o = {}) => ({ author: 'me', reviewers: [], status: { key, actors: [], ...o } })

test('statusLine says each thing once', () => {
  assert.equal(statusLine(st('approval', { detail: 'svc/finance/, **/CODEOWNERS', actors: ['x'] }), 'me', { groupLabel }), 'waiting for finance, CODEOWNERS file')
  assert.equal(statusLine(st('pipeline_failed', { actors: ['me'] }), 'me'), '') // your own turn: no "with you"
  assert.equal(statusLine({ ...st('pipeline_failed', { actors: ['anna'] }), author: 'anna' }, 'me', { name: () => 'Anna' }), 'with Anna')
  assert.equal(statusLine({ ...st('approval'), reviewers: [{ username: 'me', approved: true }] }, 'me', { focus: 'review' }), 'you approved')
  assert.equal(statusLine(st('train', { detail: 'positie 2' }), 'me'), 'positie 2')
})

test('labels and names', () => {
  assert.equal(extraLabel('Auto-merge on: merges when checks pass'), 'Auto-merge')
  assert.equal(extraLabel('Conflict'), 'Conflict')
  assert.equal(groupLabel('acme/auth/'), 'auth')
  assert.equal(groupLabel('Platform Support Team'), 'Platform Support Team')
  assert.equal(cleanTitle('Draft: nieuwe kaart'), 'nieuwe kaart')
  assert.equal(cleanTitle('[Draft] x'), 'x')
  assert.equal(withNames('sam becomes primary reviewer', { sam: { name: 'Sam Visser' } }), 'Sam Visser becomes primary reviewer')
})

import { mrActions } from './rows.js'

test('mrActions shows only what is possible; ready only on your own MR', () => {
  const keys = (mr, me = 'me') => mrActions(mr, me).map((a) => a.action)
  assert.deepEqual(keys({ author: 'me', can: {} }), [])
  assert.deepEqual(keys({ author: 'me' }), [])
  assert.deepEqual(keys({ author: 'me', can: { mergeTrain: true, rebase: true } }), ['merge_train', 'rebase'])
  assert.deepEqual(keys({ author: 'me', can: { ready: true, retry: true } }), ['retry', 'ready'])
  assert.deepEqual(keys({ author: 'anna', can: { ready: true } }), [])
  assert.deepEqual(keys({ author: 'me', can: { draft: true } }), ['draft'])
  assert.deepEqual(keys({ author: 'anna', can: { draft: true } }), [], 'draft only on your own MR')
  assert.equal(mrActions({ author: 'me', can: { merge: true } }, 'me')[0].primary, true)
})

test('optimistic: the action button disappears at once, the rest stays', async () => {
  const { optimistic } = await import('./rows.js')
  const mr = { ref: 'a!1', draft: true, topic: 'x', can: { autoMergeOn: true, merge: true, ready: true } }
  const on = optimistic(mr, { action: 'automerge_on' })
  assert.deepEqual([on.can.autoMergeOn, on.can.autoMergeOff, on.can.merge], [false, true, false])
  assert.equal(mr.can.autoMergeOn, true, 'the original is untouched, so a failure can restore it')
  assert.equal(optimistic(mr, { action: 'ready' }).draft, false)
  assert.equal(optimistic(mr, { action: 'topic', topic: ' y ' }).topic, 'y')
  assert.equal(optimistic(mr, { action: 'claim' }).topic, 'x')
})
