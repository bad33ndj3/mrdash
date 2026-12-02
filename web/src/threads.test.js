import test from 'node:test'
import assert from 'node:assert/strict'
import { byAuthor, actionLabel, change } from './threads.js'

test('threads group per author, most first, then by name', () => {
  const t = (author) => ({ id: author, author, preview: 'x', url: 'u' })
  assert.deepEqual(byAuthor([t('bob'), t('anna'), t('bob'), t('cas'), t('cas'), t('cas')]), [
    { author: 'cas', count: 3 }, { author: 'bob', count: 2 }, { author: 'anna', count: 1 },
  ])
  assert.deepEqual(byAuthor(undefined), [])
})

test('audit change handles arrays, topics and empty values', () => {
  const name = (u) => u.toUpperCase()
  assert.equal(change({ before: ['a'], after: ['b', 'c'] }, name), 'A → B, C')
  assert.equal(change({ before: [], after: ['b'] }), 'nobody → b')
  assert.equal(change({ before: '', after: 'zon' }), 'none → zon')
  assert.equal(actionLabel.handover, 'Handed over')
})
