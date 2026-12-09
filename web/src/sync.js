import { agoShort } from './lib.js'

// The server checks every open MR every 30 s while a page is open. Older than this, and "checked
// x ago" turns amber: something keeps the check from running.
export const lateAfter = 2 * 60 * 1000

// freshness turns the server's sync status (GET /api/data and every /api/events message) into
// the header line. It only shows what the server says; it never guesses.
//   sync:    { checkedAt, loadedAt, checking, loading, checkError, loadError, errorAt }
//   live:    the event stream is open (else the page does not update by itself)
//   partial: only the open MRs are in yet
//   clicked: the person clicked Refresh and waits for it
// A background check (every 30 s) does not change the line while the last check is recent: the
// header stays calm. Returns { text, tone: ''|'busy'|'late'|'bad', title, extra, extraTone }.
export function freshness(sync, { live = true, partial = false, clicked = false, now = Date.now() } = {}) {
  const s = sync || {}
  const checked = s.checkedAt ? `checked ${agoShort(s.checkedAt, now)} ago` : 'not checked yet'
  const late = !s.checkedAt || now - new Date(s.checkedAt) > lateAfter
  let out
  if (!live) {
    out = { text: `Offline · ${checked}`, tone: 'bad', title: 'The page lost its connection to mrdash serve, so nothing updates by itself. Is it still running?' }
  } else if (partial || (!s.checkedAt && s.loading)) {
    out = { text: 'Loading from GitLab…', tone: 'busy', title: 'Reading every MR; the page fills in as it goes' }
  } else if (clicked || (s.checking && late)) {
    out = { text: late ? `Checking GitLab… · last ${checked}` : 'Checking GitLab…', tone: 'busy', title: 'Comparing every open MR with GitLab' }
  } else if (s.checkError) {
    out = { text: `Check failed · ${checked}`, tone: 'bad', title: s.checkError }
  } else {
    out = { text: checked[0].toUpperCase() + checked.slice(1), tone: late ? 'late' : '', title: 'Every open MR matched GitLab at that time' }
  }
  out.extra = ''
  out.extraTone = ''
  if (live && !partial && s.checkedAt && s.loading) {
    out.extra = 'reloading all…'
    out.extraTone = 'busy'
  } else if (s.loadError) {
    out.extra = 'full reload failed'
    out.extraTone = 'bad'
    out.title += `\nFull reload: ${s.loadError}`
  }
  return out
}
