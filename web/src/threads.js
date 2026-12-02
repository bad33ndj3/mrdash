// Open threads grouped by who started them: [{author, count}], most first, then by name.
export function byAuthor(threads = []) {
  const n = new Map()
  for (const t of threads) n.set(t.author, (n.get(t.author) || 0) + 1)
  return [...n].map(([author, count]) => ({ author, count })).sort((a, b) => b.count - a.count || a.author.localeCompare(b.author))
}

export const actionLabel = {
  claim: 'Claimed', set: 'Reviewer set', handover: 'Handed over', topic: 'Topic set',
  merge: 'Merged', merge_train: 'Joined merge train', automerge_on: 'Auto-merge on', automerge_off: 'Auto-merge off',
  retry: 'Jobs retried', rebase: 'Rebase', ready: 'Marked as ready', draft: 'Marked as draft',
}

// before/after are username arrays (reviewer actions) or strings (topic).
export function change(e, name = (u) => u) {
  const f = (v) => (Array.isArray(v) ? (v.length ? v.map(name).join(', ') : 'nobody') : v || 'none')
  return `${f(e.before)} → ${f(e.after)}`
}
