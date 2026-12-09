// A fake GitLab GraphQL endpoint for mrdash tests (no dependencies).
// mrdash talks to it when MRDASH_GRAPHQL_URL points here. It recognises a request by its query text
// and answers from fixtures. Every mutation is recorded (GET /__mutations) and changes the fixtures,
// so a re-read shows the effect. Nothing here ever reaches the real GitLab.
//
//   POST /graphql        the GraphQL endpoint
//   PUT  /api/v4/projects/:id/merge_requests/:iid/rebase               REST: 202, MR no longer diverged
//   POST /api/v4/projects/:id/merge_requests/:iid/cancel_auto_merge    REST: 201; 409 when auto-merge is not set (or the MR is in the train)
//   GET  /__mutations    every write received, also the ones GitLab would refuse:
//                        GraphQL {operation, variables}; REST {operation: 'REST', method, path}.
//                        A REST path has no /api/v4/ prefix and keeps the project URL-encoded,
//                        exactly as mrdash sent it (the same string as plan.path).
//   POST /__reset        fresh fixtures, no recorded mutations
//   GET  /__requests      GraphQL requests since the last reset: {all, poll, sweep, one}
//   POST /__touch?ref=<project path>!<iid>&title=<t>   someone edits the MR: new title, updatedAt now
//   POST /__pipeline?ref=<project path>!<iid>&status=<S>  the pipeline moves on (updatedAt stays)
//   POST /__429?n=<n>     the next n GraphQL answers are HTTP 429
//   POST /__delay?ms=<n>  every GraphQL and REST answer waits n ms (slow GitLab); /__reset sets it back to 0
//   POST /__slow?ms=<n>   only the full-load queries wait n ms more (checks and single-MR reads stay fast)
//   POST /__push?ref=<project path>!<iid>   a new commit: the MR's head sha changes
//   GET  /avatars/x.png  a tiny PNG (any other /avatars/* is a 404)
import http from 'node:http'
import { buildFixtures, ME, projects } from './fixtures.mjs'

// 1x1 transparent PNG.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64')
const now = () => new Date().toISOString().replace(/\.\d+Z$/, 'Z')
const nodes = (list) => ({ nodes: list })
// Merge-train projects (GraphQL does not say; mrdash has the same fixed list).
const TRAIN_PROJECTS = new Set([projects.api, projects.infra])
const pipelineId = (m) => `gid://gitlab/Ci::Pipeline/${m.iid}`

export async function startFake({ port = 0 } = {}) {
  let base = ''
  let state
  let noteSeq = 1000
  let delay = 0
  let slow = 0
  let tooMany = 0 // the next n GraphQL answers are HTTP 429
  let complexityLimit = 250 // GitLab's limit for the poll queries
  const reset = () => { state = buildFixtures(base); state.requests = { all: 0, poll: 0, sweep: 0, one: 0 }; delay = 0; slow = 0; tooMany = 0; complexityLimit = 250 }

  const user = (u) => state.users[u] ?? (state.users[u] = { username: u, name: u, avatarUrl: null })
  const find = (project, iid) => state.mrs.find((m) => m.project === project && m.iid === String(iid))

  const noteJSON = (n, extra = {}) => ({ id: n.id, system: !!n.system, body: n.body, createdAt: n.createdAt, author: user(n.author), ...extra })
  const comments = (m) => m.comments.map((n) => noteJSON(n))
  const activity = (m) => m.activity.map((n) => noteJSON({ ...n, system: true }, { systemNoteMetadata: { action: 'reviewer' } }))

  // What GitLab offers for auto-merge: in a train project merge_train only when the MR is mergeable now.
  // A test can push a commit (POST /__push?ref=project!iid): the head sha changes, like a real push.
  const headSha = (m) => `sha-${m.iid}` + (m.pushes ? `-${m.pushes}` : '')

  function strategies(m) {
    if (m.state !== 'opened') return []
    if (!TRAIN_PROJECTS.has(m.project)) return ['merge_when_checks_pass']
    const mergeable = m.approved && m.pipeline === 'SUCCESS' && m.threads.every((t) => t.resolved) && !m.conflicts
    return mergeable ? ['merge_train', 'add_to_merge_train_when_checks_pass'] : ['add_to_merge_train_when_checks_pass']
  }

  function renderMR(m) {
    const resolvable = m.threads.length
    const rules = m.rules.map((r) => ({
      name: r.name, type: r.type, approved: r.approved, approvalsRequired: r.approvalsRequired,
      approvedBy: nodes(r.approvedBy.map(user)), eligibleApprovers: r.eligible.map(user),
    }))
    return {
      id: m.id, iid: m.iid, title: m.title, webUrl: m.webUrl, state: m.state, draft: m.draft,
      createdAt: m.createdAt, updatedAt: m.updatedAt, mergedAt: m.mergedAt, author: user(m.author),
      detailedMergeStatus: m.approved ? 'MERGEABLE' : 'NOT_APPROVED', conflicts: m.conflicts,
      autoMergeEnabled: !!m.autoMerge, autoMergeStrategy: m.autoMerge,
      mergeTrainIndex: m.train ? 0 : null, mergeTrainCar: m.train ? { id: `gid://gitlab/MergeTrains::Car/${m.iid}`, status: 'IDLE' } : null,
      headPipeline: m.pipeline ? { id: pipelineId(m), status: m.pipeline } : null,
      diffHeadSha: headSha(m), divergedFromTargetBranch: !!m.diverged, rebaseInProgress: false,
      availableAutoMergeStrategies: strategies(m),
      userPermissions: { canMerge: true, pushToSourceBranch: true, updateMergeRequest: true },
      approvalsLeft: m.approved ? 0 : Math.max(1, m.rules.filter((r) => !r.approved).length), approved: m.approved,
      approvalState: { rules },
      reviewers: nodes(m.reviewers.map((r) => ({ ...user(r.username), mergeRequestInteraction: { reviewState: r.state, approved: r.approved } }))),
      resolvableDiscussionsCount: resolvable, resolvedDiscussionsCount: m.threads.filter((t) => t.resolved).length,
    }
  }

  function discussions(m) {
    return {
      pageInfo: { hasNextPage: false },
      nodes: m.threads.map((t, i) => {
        const id = `gid://gitlab/Note/${m.iid}${i}`
        return {
          id: `gid://gitlab/Discussion/${m.iid}${i}`, resolvable: true, resolved: t.resolved,
          notes: nodes([{ id, url: `${m.webUrl}#note_${m.iid}${i}`, body: t.text, author: user(t.author) }]),
        }
      }),
    }
  }

  const projectMRs = (vars) => state.mrs.filter((m) => m.project === vars.p)

  function setReviewers(vars) {
    const m = find(vars.p, vars.iid)
    if (!m) return { errors: ['MR not found'] }
    const before = m.reviewers.map((r) => r.username)
    const added = vars.users.filter((u) => !before.includes(u))
    const removed = before.filter((u) => !vars.users.includes(u))
    m.reviewers = vars.users.map((u) => m.reviewers.find((r) => r.username === u) ?? { username: u, state: 'UNREVIEWED', approved: false })
    const mention = (list) => list.map((u) => `@${u}`).join(', ')
    if (added.length) m.activity.push({ id: `gid://gitlab/Note/${++noteSeq}`, author: ME, createdAt: now(), body: `requested review from ${mention(added)}` })
    if (removed.length) m.activity.push({ id: `gid://gitlab/Note/${++noteSeq}`, author: ME, createdAt: now(), body: `removed review request for ${mention(removed)}` })
    m.updatedAt = now()
    return { errors: [], mergeRequest: { reviewers: nodes(m.reviewers.map((r) => ({ username: r.username }))) } }
  }

  function createNote(vars) {
    const m = state.mrs.find((x) => x.id === vars.id)
    if (!m) return { errors: ['noteable not found'], note: null }
    const note = { id: `gid://gitlab/Note/${++noteSeq}`, author: ME, body: vars.body, createdAt: now() }
    m.comments.push(note)
    return { errors: [], note: { id: note.id } }
  }

  function updateNote(vars) {
    for (const m of state.mrs) {
      const n = m.comments.find((c) => c.id === vars.id)
      if (n) { n.body = vars.body; return { errors: [], note: { id: n.id } } }
    }
    return { errors: ['note not found'], note: null }
  }

  function accept(vars) {
    const m = find(vars.p, vars.iid)
    if (!m) return { errors: ['MR not found'] }
    if (vars.sha !== headSha(m)) return { errors: ['sha mismatch'] }
    if (!vars.strategy) {
      m.state = 'merged'; m.mergedAt = now(); m.autoMerge = null; m.train = false
    } else if (vars.strategy === 'MERGE_TRAIN') {
      m.train = true; m.autoMerge = 'merge_train'
    } else if (['MERGE_WHEN_CHECKS_PASS', 'ADD_TO_MERGE_TRAIN_WHEN_CHECKS_PASS'].includes(vars.strategy)) {
      m.autoMerge = vars.strategy.toLowerCase()
    } else {
      return { errors: [`unknown strategy ${vars.strategy}`] }
    }
    m.updatedAt = now()
    return { errors: [], mergeRequest: { state: m.state } }
  }

  function setDraft(vars) {
    const m = find(vars.p, vars.iid)
    if (!m) return { errors: ['MR not found'] }
    m.draft = vars.draft
    m.updatedAt = now()
    return { errors: [], mergeRequest: { draft: m.draft } }
  }

  function pipelineRetry(vars) {
    const m = state.mrs.find((x) => pipelineId(x) === vars.id)
    if (!m) return { errors: ['pipeline not found'], pipeline: null }
    m.pipeline = 'RUNNING'
    m.updatedAt = now()
    return { errors: [], pipeline: { id: vars.id, status: m.pipeline } }
  }

  // REST writes GraphQL cannot do. `rest` is the path after /api/v4/, as sent.
  function restWrite(method, rest) {
    const hit = /^projects\/([^/]+)\/merge_requests\/(\d+)\/(rebase|cancel_auto_merge)$/.exec(rest)
    if (!hit) return [404, { message: '404 Not Found' }]
    state.mutations.push({ operation: 'REST', method, path: rest })
    const m = find(decodeURIComponent(hit[1]), hit[2])
    if (!m) return [404, { message: '404 Not Found' }]
    if (hit[3] === 'rebase') {
      if (method !== 'PUT') return [405, { message: '405 Method Not Allowed' }]
      m.diverged = false
      return [202, { rebase_in_progress: true }]
    }
    if (method !== 'POST') return [405, { message: '405 Method Not Allowed' }]
    if (!m.autoMerge || m.train) return [409, { message: 'Can not cancel auto merge' }]
    m.autoMerge = null
    return [201, { iid: Number(m.iid), state: m.state }]
  }

  // Answer one GraphQL request, or throw a message for the `errors` field.
  function answer(query, vars) {
    if (query.includes('currentUser')) return { currentUser: { username: ME } }
    if (query.includes('mutation')) {
      const [operation, fn] = [
        ['mergeRequestSetReviewers', setReviewers], ['createNote', createNote], ['updateNote', updateNote],
        ['mergeRequestAccept', accept], ['mergeRequestSetDraft', setDraft], ['pipelineRetry', pipelineRetry],
      ].find(([name]) => query.includes(`${name}(input`)) ?? []
      if (!operation) throw new Error('fake gitlab: unknown mutation')
      state.mutations.push({ operation, variables: structuredClone(vars) })
      return { [operation]: fn(vars) }
    }
    // The incremental poll: all projects aliased in one query (p0, p1, ...).
    if (query.includes('p0: project(fullPath: $p0)')) {
      // Like GitLab: cost per aliased project as measured on gitlab.com; over the limit is an error.
      const cost = query.includes('iids:') ? 74 : query.includes('state: opened') ? 43 : 14
      const n = (query.match(/p\d+: project\(fullPath:/g) || []).length
      if (n * cost > complexityLimit) throw new Error(`Query has complexity of ${n * cost}, which exceeds max complexity of ${complexityLimit}`)
      const out = {}
      for (let i = 0; vars[`p${i}`]; i++) {
        const mrs = projectMRs({ p: vars[`p${i}`] })
        const r = (out[`p${i}`] = {})
        if (query.includes(`iids: $i${i}`)) { // busy check: these MRs, with their fingerprint
          const iids = vars[`i${i}`] ?? []
          const list = mrs.filter((m) => iids.includes(m.iid)).map(renderMR)
          r.open = { count: list.length, nodes: list }
        } else if (query.includes('state: opened')) { // sweep: every open MR
          const open = mrs.filter((m) => m.state === 'opened').map(renderMR)
          r.open = { count: open.length, nodes: open }
        }
        if (query.includes('changed:')) {
          const since = Date.parse(vars.since)
          const list = mrs.filter((m) => Date.parse(m.updatedAt) > since).map((m) => ({ iid: m.iid, state: m.state, updatedAt: m.updatedAt, author: user(m.author) }))
          r.changed = { count: list.length, nodes: list }
        }
      }
      state.requests.poll++
      if (query.includes('state: opened')) state.requests.sweep++
      return out
    }
    if (query.includes('mergeRequest(iid:')) {
      state.requests.one++
      const m = find(vars.p, vars.iid)
      return { project: { mergeRequest: m && { ...renderMR(m), notes: nodes(activity(m)), comments: nodes(comments(m)), discussions: discussions(m) } } }
    }
    const page = (list) => ({ project: { mergeRequests: { pageInfo: { hasNextPage: false, endCursor: null }, nodes: list } } })
    if (query.includes('discussions(')) {
      const iids = vars.iids ?? []
      return page(projectMRs(vars).filter((m) => iids.includes(m.iid)).map((m) => ({ iid: m.iid, discussions: discussions(m) })))
    }
    if (query.includes('state: merged')) {
      const since = vars.since ? Date.parse(vars.since) : 0
      const before = vars.before ? Date.parse(vars.before) : Infinity
      const merged = projectMRs(vars).filter((m) => m.state === 'merged' && Date.parse(m.mergedAt) >= since && Date.parse(m.mergedAt) <= before)
      return page(merged.map((m) => ({ ...renderMR(m), notes: nodes(comments(m)) })))
    }
    if (query.includes('state: opened')) return page(projectMRs(vars).filter((m) => m.state === 'opened').map(renderMR))
    if (query.includes('iids:') && query.includes('approvalState')) { // open MRs by iid, all fields
      const iids = vars.iids ?? []
      return page(projectMRs(vars).filter((m) => iids.includes(m.iid)).map(renderMR))
    }
    if (query.includes('iids:')) {
      const iids = vars.iids ?? []
      return page(projectMRs(vars).filter((m) => iids.includes(m.iid)).map((m) => ({ iid: m.iid, notes: nodes(activity(m)), comments: nodes(comments(m)) })))
    }
    throw new Error('fake gitlab: unknown query')
  }

  const json = (res, code, body) => { res.writeHead(code, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(body)) }
  const server = http.createServer((req, res) => {
    const path = new URL(req.url, 'http://x').pathname
    if (req.method === 'GET' && path === '/avatars/x.png') { res.writeHead(200, { 'Content-Type': 'image/png' }); return res.end(PNG) }
    if (req.method === 'GET' && path.startsWith('/avatars/')) { res.writeHead(404); return res.end('no such avatar') }
    if (req.method === 'GET' && path === '/__mutations') return json(res, 200, state.mutations)
    if (req.method === 'POST' && path === '/__reset') { reset(); return json(res, 200, { ok: true }) }
    if (req.method === 'GET' && path === '/__requests') return json(res, 200, state.requests)
    if (req.method === 'POST' && path === '/__429') { tooMany = Number(new URL(req.url, 'http://x').searchParams.get('n')) || 1; return json(res, 200, { tooMany }) }
    if (req.method === 'POST' && (path === '/__touch' || path === '/__pipeline')) {
      const q = new URL(req.url, 'http://x').searchParams
      const [project, iid] = q.get('ref').split('!')
      const m = find(project, iid)
      if (!m) return json(res, 404, { error: 'no such MR' })
      if (path === '/__touch') { m.title = q.get('title') ?? m.title; m.updatedAt = now() } else m.pipeline = q.get('status') // a pipeline never bumps updatedAt
      return json(res, 200, { ok: true })
    }
    if (req.method === 'POST' && path === '/__slow') { slow = Number(new URL(req.url, 'http://x').searchParams.get('ms')) || 0; return json(res, 200, { slow }) }
    if (req.method === 'POST' && path === '/__delay') { delay = Number(new URL(req.url, 'http://x').searchParams.get('ms')) || 0; return json(res, 200, { delay }) }
    if (req.method === 'POST' && path === '/__push') {
      const [project, iid] = new URL(req.url, 'http://x').searchParams.get('ref').split('!')
      const m = find(project, iid)
      if (!m) return json(res, 404, { error: 'no such MR' })
      m.pushes = (m.pushes || 0) + 1
      return json(res, 200, { sha: headSha(m) })
    }
    if (path.startsWith('/api/v4/')) {
      return void setTimeout(() => {
        const [code, body] = restWrite(req.method, path.slice('/api/v4/'.length))
        json(res, code, body)
      }, delay)
    }
    if (req.method === 'POST' && path === '/graphql') {
      let raw = ''
      req.on('data', (c) => (raw += c))
      req.on('end', () => {
        let light = true
        try { const q = JSON.parse(raw).query; light = q.includes('mergeRequest(iid:') || /p\d+: project/.test(q) } catch {}
        setTimeout(() => {
        state.requests.all++
        if (tooMany > 0) { tooMany--; return json(res, 429, { message: '429 Too Many Requests' }) }
        try {
          const { query, variables } = JSON.parse(raw)
          json(res, 200, { data: answer(query, variables ?? {}) })
        } catch (e) {
          json(res, 200, { errors: [{ message: e.message }] })
        }
        }, delay + (light ? 0 : slow))
      })
      return
    }
    res.writeHead(404); res.end()
  })
  await new Promise((resolve) => server.listen(port, '127.0.0.1', resolve))
  base = `http://127.0.0.1:${server.address().port}`
  reset()
  return { url: base, close: () => new Promise((r) => { server.closeAllConnections(); server.close(r) }) }
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const { url } = await startFake({ port: Number(process.env.PORT) || 0 })
  console.log(`fake gitlab on ${url}/graphql`)
}
