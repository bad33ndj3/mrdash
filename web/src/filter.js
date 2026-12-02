// Free-text filter: every word must occur in the title, ref, topic, author or a reviewer (name or username).
export function matches(mr, text = '', name = (u) => u) {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) return true
  const people = [mr.author, ...mr.reviewers.map((r) => r.username)]
  const hay = [mr.title, mr.ref, mr.topic || '', ...people, ...people.map(name)].join(' ').toLowerCase()
  return words.every((w) => hay.includes(w))
}
