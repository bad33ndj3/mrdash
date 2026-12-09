// The status track: every MR sits at one stop between draft and merged.
export const stops = ['Draft', 'Review', 'Fix', 'Ready', 'Train', 'Merged']

const stopOf = {
  draft: 0, approval: 1, threads: 1, running: 1, unknown: 1,
  pipeline_failed: 2, conflict: 2, ready: 3, train: 4, merged: 5,
}
const toneOf = {
  draft: 'idle', approval: 'wait', threads: 'wait', running: 'wait', unknown: 'idle',
  pipeline_failed: 'stop', conflict: 'stop', ready: 'go', train: 'rail', merged: 'idle',
}
export const stop = (key) => stopOf[key] ?? 1
export const tone = (key) => toneOf[key] ?? 'idle'

// Plural labels for topic counts ("3 merged, 1 pipeline failed").
export const countLabel = {
  merged: 'merged', draft: 'draft', train: 'in the train', ready: 'ready to merge',
  pipeline_failed: 'pipeline failed', conflict: 'conflict', approval: 'waiting for approval',
  threads: 'open threads', running: 'pipeline running', unknown: 'unknown',
}
export const statusOrder = Object.keys(countLabel)

export const reviewLabel = {
  UNREVIEWED: 'not looked at yet', REVIEW_STARTED: 'is reviewing', REVIEWED: 'has commented',
  REQUESTED_CHANGES: 'asked for changes', APPROVED: 'approved', UNAPPROVED: 'approval withdrawn',
  REMOVED: 'no longer a reviewer',
}

export function ago(iso, now = Date.now()) {
  const s = (now - new Date(iso)) / 1000
  if (s < 3600) return `${Math.max(1, Math.round(s / 60))} min`
  if (s < 86400) return `${Math.round(s / 3600)} h`
  return `${Math.round(s / 86400)} d`
}

// "12 s" under a minute, else like ago(): the live freshness in the header.
export function agoShort(iso, now = Date.now()) {
  const s = (now - new Date(iso)) / 1000
  return s < 60 ? `${Math.max(0, Math.round(s))} s` : ago(iso, now)
}

export function when(iso) {
  return new Date(iso).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

export async function api(path, body, method = 'POST') {
  const res = await fetch(path, body ? { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : {})
  const data = await res.json()
  if (!res.ok) throw Object.assign(new Error(data.error || res.statusText), { status: res.status, data })
  return data
}

// The signed-in user, set once the first snapshot arrives (Who uses it to ring your own photo).
export const session = { me: '' }

// Readable approval-rule names: "svc/finance/" -> "finance", "**/CODEOWNERS" -> "CODEOWNERS file".
export function groupLabel(name = '') {
  if (/CODEOWNERS/i.test(name)) return 'CODEOWNERS file'
  const parts = name.replace(/^\*\*\//, '').split('/').filter(Boolean)
  return parts.length ? parts[parts.length - 1] : name
}

// "Draft: x" and "[Draft] x" lose the prefix: the badge already says Draft.
export const cleanTitle = (t = '') => t.replace(/^\s*(\[draft\]|\(draft\)|draft:|wip:)\s*/i, '')

export const pipelineLabel = {
  SUCCESS: 'passed', FAILED: 'failed', RUNNING: 'running', PENDING: 'pending', CREATED: 'created',
  CANCELED: 'canceled', CANCELING: 'canceling', SKIPPED: 'skipped', MANUAL: 'waiting for a manual step',
  SCHEDULED: 'scheduled', PREPARING: 'preparing', WAITING_FOR_RESOURCE: 'waiting for a runner', WAITING_FOR_CALLBACK: 'waiting',
}

// Usernames in a server sentence become display names ("sam becomes ..." -> "Sam Visser becomes ...").
export function withNames(text = '', users = {}) {
  return text.replace(/[\w.\-]+/g, (w) => users[w]?.name || w)
}

// Group order for "Status" follows what to do first; drafts last.
export const actionOrder = ['ready', 'pipeline_failed', 'conflict', 'threads', 'approval', 'running', 'unknown', 'train', 'draft', 'merged']

// Links come from GitLab data: only http(s), never javascript: or data:.
export const safeUrl = (u) => (/^https?:\/\//i.test(u ?? '') ? u : undefined)

// Same text as `mrdash copy --mr`: the server formats it (status, link, title), the page only puts it on the clipboard.
export async function copyRefs(refs) {
  const res = await fetch('/api/copy?' + refs.map((r) => 'mr=' + encodeURIComponent(r)).join('&'))
  if (!res.ok) throw new Error((await res.json()).error)
  await navigator.clipboard.writeText(await res.text())
}
