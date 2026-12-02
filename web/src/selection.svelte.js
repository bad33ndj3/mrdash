// The MR selection: one set of refs for the whole page, so it survives switching tabs and groups.
import { rangeSelect, toggleAll } from './select.js'

export const sel = $state({ refs: [], last: '' })

// Click toggles one ref; shift-click selects the range from the last click within `list` (visible order).
export function pick(ref, list, shift) {
  sel.refs = rangeSelect(sel.refs, sel.last, ref, list, shift)
  sel.last = ref
}

// "Select everything in this group": select all when not all are selected, else deselect them.
export function pickAll(refs) {
  sel.refs = toggleAll(sel.refs, refs)
}

export function clear() {
  sel.refs = []
  sel.last = ''
}
