// Group-by for MR lists. A group is { key, label, mrs }; an MR with several reviewers
// sits under every reviewer.
import { actionOrder } from './lib.js'

export const groupOptions = [
  ['none', 'None'], ['author', 'Author'], ['reviewer', 'Reviewer'],
  ['repo', 'Repo'], ['topic', 'Topic'], ['status', 'Status'],
]

const short = (project) => project.slice(project.lastIndexOf('/') + 1)
const actionRank = (key) => { const i = actionOrder.indexOf(key); return i < 0 ? actionOrder.length : i }

// Where one MR goes: a list of [key, label, sortRank]. Rank decides the group order; ties sort by label.
function keysOf(mr, by, name) {
  switch (by) {
    case 'author': return [[mr.author, name(mr.author), 0]]
    case 'reviewer':
      return mr.reviewers.length
        ? mr.reviewers.map((r) => [r.username, name(r.username), 0])
        : [['', 'No reviewer', 1]]
    case 'repo': return [[mr.project, short(mr.project), 0]]
    case 'topic': return mr.topic ? [[mr.topic, mr.topic, 0]] : [['', 'No topic', 1]]
    case 'status': return [[mr.status.key, mr.status.label, actionRank(mr.status.key)]]
  }
  return []
}

export function groupMRs(mrs, by, name = (u) => u) {
  if (by === 'none' || !by) return [{ key: '', label: '', mrs }]
  const groups = new Map()
  for (const mr of mrs) {
    for (const [key, label, rank] of keysOf(mr, by, name)) {
      if (!groups.has(key)) groups.set(key, { key, label, rank, mrs: [] })
      groups.get(key).mrs.push(mr)
    }
  }
  return [...groups.values()].sort((a, b) => a.rank - b.rank || a.label.localeCompare(b.label, 'en'))
}

// Without grouping, drafts leave the list and become one folded line at the bottom ("3 drafts").
export function splitDrafts(mrs) {
  return { work: mrs.filter((m) => m.status.key !== 'draft'), drafts: mrs.filter((m) => m.status.key === 'draft') }
}

// Folded by default: drafts everywhere, and "Waiting for approval" on My MRs (others must act, not you).
export function defaultShut(view, by, key) {
  if (key === 'draft' && (by === 'status' || by === 'none')) return true
  return view === 'mine' && by === 'status' && key === 'approval'
}

// Collapsed state is stored per view as "<groupBy>:<group key>" for each group whose state differs
// from its default, so a group that starts folded can be kept open (and the other way round).
export const collapseKey = (by, key) => `${by}:${key}`
export function toggled(list = [], by, key) {
  const k = collapseKey(by, key)
  return list.includes(k) ? list.filter((x) => x !== k) : [...list, k]
}
export const isShut = (list = [], view, by, key) => defaultShut(view, by, key) !== list.includes(collapseKey(by, key))
