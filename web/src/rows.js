// Row helpers: who to show in the reviewer column, and rule counts.

// One slot per codeowner group (or "Anyone"): the primary reviewer with a tick when the group approved,
// an empty slot when nobody is chosen. Same person in several groups is shown once. `more` = other assigned reviewers.
export function reviewerSlots(mr) {
  const groups = mr.groups.filter((g) => g.type !== 'REGULAR')
  const slots = new Map()
  let empty = null
  let more = 0
  for (const g of groups) {
    const user = g.primary || g.approvedBy[0]
    more += Math.max(0, g.assigned.length - (g.primary ? 1 : 0))
    if (!user) {
      empty ??= { user: '', approved: false, groups: [] }
      empty.groups.push(g.name)
      continue
    }
    const s = slots.get(user) ?? { user, approved: false, groups: [] }
    s.approved ||= g.approved
    s.groups.push(g.name)
    slots.set(user, s)
  }
  return { slots: [...slots.values(), ...(empty ? [empty] : [])], more }
}

// "3 of 5 rules approved": GitLab's approvalsLeft is a sum over rules, so count the rules themselves.
export function rulesApproved(mr) {
  return { done: mr.groups.filter((g) => g.approved).length, total: mr.groups.length }
}

export function statusCounts(mrs) {
  const n = {}
  for (const m of mrs) n[m.status.key] = (n[m.status.key] || 0) + 1
  return n
}

// Today/yesterday in words, otherwise the date: easier to scan than "1 dec, 15:26".
export function whenRel(iso, now = new Date()) {
  const d = new Date(iso)
  const t = d.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
  const day = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate())
  const diff = Math.round((day(now) - day(d)) / 86400000)
  if (diff === 0) return `today ${t}`
  if (diff === 1) return `yesterday ${t}`
  return `${d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })} ${t}`
}

// One short line under the badge: the thing the badge does not say yet, said once.
// - approval: which groups, in readable names
// - someone else must act: "with <name>"
// - your own turn on your own MR: nothing ("with you" on every row is noise)
export function statusLine(mr, me, { name = (u) => u, groupLabel = (g) => g, focus = '' } = {}) {
  const st = mr.status
  if (focus === 'review' && mr.reviewers.some((r) => r.username === me && r.approved)) return 'you approved'
  if (st.key === 'approval') {
    const groups = (st.detail || '').split(', ').filter(Boolean).map(groupLabel)
    return groups.length ? 'waiting for ' + [...new Set(groups)].join(', ') : ''
  }
  if (st.key === 'train' || st.key === 'unknown') return st.detail || ''
  const others = st.actors.filter((a) => a !== me)
  if (!others.length || st.key === 'threads' && mr.author === me) return ''
  return 'with ' + others.map(name).join(', ')
}

// Extra labels shown small next to the line: the long auto-merge sentence becomes "Auto-merge".
export const extraLabel = (l) => (l.startsWith('Auto-merge') ? 'Auto-merge' : l)

// The MR actions the panel offers: only what GitLab allows right now (mr.can, computed by the server).
// Draft -> ready only on your own MR. Merge is primary: it is the one thing a ready MR still needs.
export function mrActions(mr, me) {
  const c = mr.can || {}
  const out = []
  if (c.merge) out.push({ action: 'merge', label: 'Merge', primary: true })
  if (c.mergeTrain) out.push({ action: 'merge_train', label: 'Add to merge train', primary: true })
  if (c.autoMergeOn) out.push({ action: 'automerge_on', label: 'Auto-merge on' })
  if (c.autoMergeOff) out.push({ action: 'automerge_off', label: 'Auto-merge off' })
  if (c.retry) out.push({ action: 'retry', label: 'Retry failed jobs' })
  if (c.rebase) out.push({ action: 'rebase', label: 'Rebase' })
  if (c.ready && mr.author === me) out.push({ action: 'ready', label: 'Mark as ready' })
  if (c.draft && mr.author === me) out.push({ action: 'draft', label: 'Mark as draft' })
  return out
}

// What the row says while a write is in flight.
export const busyLabel = {
  claim: 'Claiming', set: 'Setting reviewer', handover: 'Handing over', topic: 'Setting topic',
  merge: 'Merging', merge_train: 'Adding to merge train', automerge_on: 'Turning auto-merge on',
  automerge_off: 'Turning auto-merge off', retry: 'Retrying jobs', rebase: 'Rebasing', ready: 'Marking as ready',
  draft: 'Marking as draft',
}

// The MR as it will look once the write lands, shown at once; the server's fresh copy replaces it.
// Only what the action surely changes; the status itself waits for GitLab.
export function optimistic(mr, body) {
  const m = { ...mr, can: { ...mr.can } }
  const c = m.can
  switch (body.action) {
    case 'automerge_on': c.autoMergeOn = false; c.autoMergeOff = true; c.merge = false; c.mergeTrain = false; break
    case 'automerge_off': c.autoMergeOff = false; break
    case 'merge': case 'merge_train': c.merge = false; c.mergeTrain = false; c.autoMergeOn = false; break
    case 'retry': c.retry = false; m.pipeline = 'RUNNING'; break
    case 'rebase': c.rebase = false; break
    case 'ready': c.ready = false; m.draft = false; break
    case 'draft': c.draft = false; m.draft = true; break
    case 'topic': m.topic = body.topic?.trim() || ''; break
  }
  return m
}
