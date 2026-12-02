// Free-text filter: every word must occur in the title, ref, topic, author or a reviewer (name or username).
export function matches(mr, text = '', name = (u) => u) {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) return true
  const people = [mr.author, ...mr.reviewers.map((r) => r.username)]
  const hay = [mr.title, mr.ref, mr.topic || '', ...people, ...people.map(name)].join(' ').toLowerCase()
  return words.every((w) => hay.includes(w))
}

// Repo filter: `selected` is the saved list of project paths, `all` the repos that occur in this view.
// A saved repo that no longer occurs is ignored; nothing left (or everything) means "all repos".
export function activeRepos(selected = [], all = []) {
  const keep = selected.filter((r) => all.includes(r))
  return keep.length === all.length ? [] : keep
}

export const shortRepo = (p) => p.slice(p.lastIndexOf('/') + 1)

// Text on the filter button: "All repos", "api", "api, web", "3 repos".
export function repoLabel(active) {
  if (!active.length) return 'All repos'
  if (active.length <= 2) return active.map(shortRepo).join(', ')
  return `${active.length} repos`
}

// Click on one checkbox: add or remove that repo. Returns the new list to save ([] = all).
export function toggleRepo(active, all, repo) {
  const cur = active.length ? active : all
  const next = cur.includes(repo) ? cur.filter((r) => r !== repo) : [...cur, repo]
  return next.length ? activeRepos(next, all) : active // the last repo cannot be unticked
}
