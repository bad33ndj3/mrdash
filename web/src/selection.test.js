import test from 'node:test'
import assert from 'node:assert/strict'
import { rangeSelect } from './select.js'

test('shift-click selects the range between the last click and this one, in list order', () => {
  const list = ['a', 'b', 'c', 'd', 'e']
  assert.deepEqual(rangeSelect([], '', 'b', list, false), ['b'])
  assert.deepEqual(rangeSelect(['b'], 'b', 'd', list, true), ['b', 'c', 'd'])
  assert.deepEqual(rangeSelect(['b'], 'b', 'b', list, false), []) // plain click toggles off
  assert.deepEqual(rangeSelect(['x'], 'd', 'b', list, true), ['x', 'b', 'c', 'd'])
  assert.deepEqual(rangeSelect([], 'zz', 'b', list, true), ['b']) // last click not in this list: plain toggle
})

import { toggleAll } from './select.js'
test('alles in deze groep: select all, or clear the group when all were selected', () => {
  assert.deepEqual(toggleAll(['x', 'a'], ['a', 'b']), ['x', 'a', 'b'])
  assert.deepEqual(toggleAll(['x', 'a', 'b'], ['a', 'b']), ['x'])
})
