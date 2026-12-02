// Pure selection logic (tested with node); selection.svelte.js holds the reactive state.
export function rangeSelect(refs, last, ref, list = [], shift = false) {
  const i = list.indexOf(ref)
  const j = list.indexOf(last)
  if (shift && i >= 0 && j >= 0) return [...new Set([...refs, ...list.slice(Math.min(i, j), Math.max(i, j) + 1)])]
  return refs.includes(ref) ? refs.filter((r) => r !== ref) : [...refs, ref]
}

export function toggleAll(refs, group) {
  return group.every((r) => refs.includes(r)) ? refs.filter((r) => !group.includes(r)) : [...new Set([...refs, ...group])]
}
