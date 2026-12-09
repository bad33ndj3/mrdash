import test from 'node:test'
import assert from 'node:assert/strict'
import { freshness } from './sync.js'

const now = Date.parse('2026-12-09T12:00:00Z')
const at = (sec) => new Date(now - sec * 1000).toISOString()

test('idle and recent: plain "Checked 12 s ago"', () => {
  const f = freshness({ checkedAt: at(12) }, { now })
  assert.equal(f.text, 'Checked 12 s ago')
  assert.equal(f.tone, '')
  assert.equal(f.extra, '')
})

test('old check while idle turns amber', () => {
  assert.equal(freshness({ checkedAt: at(3 * 3600) }, { now }).tone, 'late')
})

test('a background check keeps the line calm while the last check is recent', () => {
  const f = freshness({ checkedAt: at(25), checking: at(1) }, { now })
  assert.equal(f.text, 'Checked 25 s ago')
  assert.equal(f.tone, '')
})

test('a click or a late check says it is checking, with the old time when that is old', () => {
  assert.equal(freshness({ checkedAt: at(10), checking: at(1) }, { now, clicked: true }).text, 'Checking GitLab…')
  assert.equal(freshness({ checkedAt: at(3 * 3600), checking: at(1) }, { now }).text, 'Checking GitLab… · last checked 3 h ago')
})

test('a failed check is red, with the error as title', () => {
  const f = freshness({ checkedAt: at(300), checkError: 'GitLab 502' }, { now })
  assert.equal(f.text, 'Check failed · checked 5 min ago')
  assert.equal(f.tone, 'bad')
  assert.equal(f.title, 'GitLab 502')
})

test('a full load runs beside the check line, never instead of it', () => {
  const f = freshness({ checkedAt: at(5), loading: at(20) }, { now })
  assert.equal(f.text, 'Checked 5 s ago')
  assert.equal(f.extra, 'reloading all…')
})

test('the first load, before any check', () => {
  assert.equal(freshness({ loading: at(2) }, { now }).text, 'Loading from GitLab…')
  assert.equal(freshness({ checkedAt: '', loading: at(2) }, { now, partial: true }).tone, 'busy')
})

test('offline wins: the page does not update by itself', () => {
  const f = freshness({ checkedAt: at(30), checking: at(1) }, { now, live: false })
  assert.equal(f.text, 'Offline · checked 30 s ago')
  assert.equal(f.tone, 'bad')
})

test('a failed full load shows next to a good check', () => {
  const f = freshness({ checkedAt: at(5), loadError: 'timeout' }, { now })
  assert.equal(f.text, 'Checked 5 s ago')
  assert.equal(f.extra, 'full reload failed')
  assert.match(f.title, /timeout/)
})
