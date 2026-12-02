// Fixture data for the fake GitLab. Nothing here is real: names, projects and MRs are made up.
// buildFixtures(base) returns fresh, mutable state; `base` is the fake's own URL (for avatars).

export const ME = 'sam'

const ago = (hours) => new Date(Date.now() - hours * 3600e3).toISOString().replace(/\.\d+Z$/, 'Z')

export function buildUsers(base) {
  return {
    sam: { username: 'sam', name: 'Sam Visser', avatarUrl: null },
    anna: { username: 'anna', name: 'Anna Jansen', avatarUrl: `${base}/avatars/x.png` }, // loads
    bob: { username: 'bob', name: 'Bob de Vries', avatarUrl: `${base}/avatars/missing.png` }, // 404: initials fallback
    carol: { username: 'carol', name: 'Carol Peters', avatarUrl: null },
  }
}

const P = {
  api: 'acme/api',
  web: 'acme/web',
  billing: 'acme/billing',
  data: 'acme/data',
  infra: 'acme/infra',
}

const TOPIC = '\n\n<!-- mrdash:onderwerp -->'

let seq = 0
const noteId = () => `gid://gitlab/Note/${++seq}`

// A code-owner approval rule.
const rule = (name, eligible, approvedBy = []) => ({
  name, type: 'CODE_OWNER', approved: approvedBy.length > 0, approvalsRequired: 1, approvedBy, eligible,
})

// n discussions started by `author`; `resolved` ones are resolved.
const thread = (author, text, resolved = false) => ({ author, text, resolved })

function mr(project, iid, o) {
  return {
    project, iid: String(iid), title: o.title, author: o.author ?? ME, draft: false, state: 'opened',
    pipeline: 'SUCCESS', conflicts: false, autoMerge: null, train: false, diverged: false, approved: false, rules: [], reviewers: [],
    threads: [], comments: [], activity: [], mergedAt: null, createdAt: ago(48), updatedAt: ago(1), ...o,
  }
}

const reviewer = (username, state = 'UNREVIEWED', approved = false) => ({ username, state, approved })
const topicComment = (author, topic, at, label = 'Topic') => ({ id: noteId(), author, body: `${label}: ${topic}${TOPIC}`, createdAt: at })

export function buildFixtures(base) {
  seq = 0
  const mrs = [
    // api: the status rules
    mr(P.api, 101, { title: 'Merged: dark mode basics', state: 'merged', mergedAt: ago(48), updatedAt: ago(48), approved: true,
      comments: [topicComment(ME, 'dark mode', ago(60), 'Onderwerp')] }), // an old Dutch comment: still read
    mr(P.api, 102, { title: 'Draft with failed pipeline and conflict', draft: true, pipeline: 'FAILED', conflicts: true, updatedAt: ago(2) }),
    mr(P.api, 103, { title: 'Draft only', draft: true, updatedAt: ago(3) }),
    mr(P.api, 104, { title: 'Auto-merge on without approval', pipeline: 'RUNNING', autoMerge: 'merge_when_checks_pass', updatedAt: ago(4),
      rules: [rule('API Team', ['anna', 'bob'])], reviewers: [reviewer('anna')] }),
    mr(P.api, 105, { title: 'Not approved with open thread', updatedAt: ago(5), diverged: true, // behind main: offers Rebase
      rules: [rule('API Team', ['anna', 'bob'])], reviewers: [reviewer('anna', 'REVIEWED')],
      threads: [thread('anna', 'Why no transaction here?')] }),
    mr(P.api, 106, { title: 'Approved with open threads', approved: true, updatedAt: ago(6),
      rules: [rule('API Team', ['anna', 'bob'], ['anna'])],
      reviewers: [reviewer('anna', 'APPROVED', true), reviewer('bob', 'REVIEWED')],
      threads: [thread('anna', 'Rename this function'), thread('anna', 'Test missing for the error path'), thread('bob', 'Do not log this at info'),
        thread('carol', 'Already fixed', true)] }),
    mr(P.api, 107, { title: 'Ready to merge', approved: true, updatedAt: ago(7),
      comments: [topicComment('anna', 'their topic', ago(9))], // someone else's old topic comment: never imported
      rules: [rule('API Team', ['anna', 'bob'], ['bob'])], reviewers: [reviewer('bob', 'APPROVED', true)] }),
    // web: claim, review, two reviewers
    mr(P.web, 201, { title: 'Claim me: new card layout', author: 'anna', updatedAt: ago(1),
      rules: [rule('Web Team', [ME, 'bob'])] }),
    mr(P.web, 202, { title: 'Review for me', author: 'anna', updatedAt: ago(2),
      rules: [rule('Web Team', [ME])], reviewers: [reviewer(ME)] }),
    mr(P.web, 203, { title: 'Two reviewers', updatedAt: ago(8),
      rules: [rule('Web Team', ['anna', 'bob'])], reviewers: [reviewer('anna'), reviewer('bob')] }),
    // data: a ready MR in a project without a merge train (plain Merge)
    mr(P.data, 401, { title: 'Ready in data', approved: true, updatedAt: ago(11),
      rules: [rule('Data Team', ['carol'], ['carol'])], reviewers: [reviewer('carol', 'APPROVED', true)] }),
    // billing: a project without code owners
    mr(P.billing, 301, { title: 'Billing migration', author: 'bob', updatedAt: ago(9) }),
    // infra: topic on an open MR, red pipeline
    mr(P.infra, 501, { title: 'Deploy job with failed pipeline', pipeline: 'FAILED', updatedAt: ago(10),
      rules: [rule('Infra Team', ['anna'])], comments: [topicComment(ME, 'dark mode', ago(20))] }),
  ]
  mrs.forEach((m, i) => { m.id = `gid://gitlab/MergeRequest/${9000 + i}`; m.webUrl = `https://gitlab.example/${m.project}/-/merge_requests/${m.iid}` })
  return { users: buildUsers(base), mrs, mutations: [] }
}

export const projects = P
