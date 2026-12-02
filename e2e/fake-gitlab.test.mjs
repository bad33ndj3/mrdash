import test from 'node:test'
import assert from 'node:assert/strict'
import { startFake } from './fake-gitlab.mjs'

const fake = await startFake()
test.after(() => fake.close())
const gql = async (query, variables = {}) => (await (await fetch(`${fake.url}/graphql`, { method: 'POST', body: JSON.stringify({ query, variables }) })).json())
const muts = async () => (await fetch(`${fake.url}/__mutations`)).json()
const reset = () => fetch(`${fake.url}/__reset`, { method: 'POST' })

test('answers currentUser and open MRs per project', async () => {
  assert.equal((await gql('query { currentUser { username } }')).data.currentUser.username, 'sam')
  const r = await gql('query($p: ID!) { project(fullPath: $p) { mergeRequests(state: opened, first: 100) { nodes { iid } } } }', { p: 'acme/api' })
  assert.ok(r.data.project.mergeRequests.nodes.some((n) => n.iid === '104'))
})

test('a reviewer mutation is recorded and visible on re-read', async () => {
  await reset()
  const q = 'mutation($p: ID!, $iid: String!, $users: [String!]!) { mergeRequestSetReviewers(input: {projectPath: $p}) { errors } }'
  const vars = { p: 'acme/web', iid: '201', users: ['sam'] }
  assert.deepEqual((await gql(q, vars)).data.mergeRequestSetReviewers.errors, [])
  assert.deepEqual(await muts(), [{ operation: 'mergeRequestSetReviewers', variables: vars }])
  const one = await gql('query($p: ID!, $iid: String!) { project(fullPath: $p) { mergeRequest(iid: $iid) { reviewers { nodes { username } } } } }', vars)
  assert.deepEqual(one.data.project.mergeRequest.reviewers.nodes.map((n) => n.username), ['sam'])
})

test('avatars: x.png loads, others are 404', async () => {
  assert.equal((await fetch(`${fake.url}/avatars/x.png`)).status, 200)
  assert.equal((await fetch(`${fake.url}/avatars/missing.png`)).status, 404)
})

const API = 'acme/api'
const ENC = encodeURIComponent(API)
const ACCEPT = 'mutation($p: ID!, $iid: String!, $sha: String!, $strategy: MergeStrategyEnum) { mergeRequestAccept(input: {projectPath: $p}) { errors mergeRequest { state } } }'
const rest = (method, path) => fetch(`${fake.url}/api/v4/${path}`, { method })

test('renders the new MR fields', async () => {
  await reset()
  const full = await gql(`query($p: ID!, $iid: String!) { project(fullPath: $p) { mergeRequest(iid: $iid) {
    diffHeadSha divergedFromTargetBranch rebaseInProgress availableAutoMergeStrategies
    userPermissions { canMerge pushToSourceBranch updateMergeRequest } headPipeline { id status } mergeTrainCar { id } } } }`, { p: API, iid: '107' })
  // The fake ignores the selection and renders everything: compare only the new fields.
  const { diffHeadSha, divergedFromTargetBranch, rebaseInProgress, availableAutoMergeStrategies, userPermissions, headPipeline, mergeTrainCar } = full.data.project.mergeRequest
  assert.deepEqual({ diffHeadSha, divergedFromTargetBranch, rebaseInProgress, availableAutoMergeStrategies, userPermissions, headPipeline, mergeTrainCar }, {
    diffHeadSha: 'sha-107', divergedFromTargetBranch: false, rebaseInProgress: false,
    availableAutoMergeStrategies: ['merge_train', 'add_to_merge_train_when_checks_pass'],
    userPermissions: { canMerge: true, pushToSourceBranch: true, updateMergeRequest: true },
    headPipeline: { id: 'gid://gitlab/Ci::Pipeline/107', status: 'SUCCESS' }, mergeTrainCar: null,
  })
  const strategies = async (p, iid) => (await gql(`query($p: ID!, $iid: String!) { project(fullPath: $p) { mergeRequest(iid: $iid) { availableAutoMergeStrategies } } }`, { p, iid })).data.project.mergeRequest.availableAutoMergeStrategies
  assert.deepEqual(await strategies(API, '106'), ['add_to_merge_train_when_checks_pass']) // open threads: not mergeable
  assert.deepEqual(await strategies('acme/data', '401'), ['merge_when_checks_pass'])
  const div = await gql('query($p: ID!, $iid: String!) { project(fullPath: $p) { mergeRequest(iid: $iid) { divergedFromTargetBranch } } }', { p: API, iid: '105' })
  assert.equal(div.data.project.mergeRequest.divergedFromTargetBranch, true)
})

const state = async (p, iid) => (await gql(`query($p: ID!, $iid: String!) { project(fullPath: $p) { mergeRequest(iid: $iid) {
  state draft mergedAt autoMergeEnabled autoMergeStrategy mergeTrainIndex mergeTrainCar { id status } headPipeline { status } divergedFromTargetBranch } } }`, { p, iid })).data.project.mergeRequest

test('mergeRequestAccept: sha mismatch is refused, no strategy merges now', async () => {
  await reset()
  const q = { p: 'acme/data', iid: '401' }
  assert.deepEqual((await gql(ACCEPT, { ...q, sha: 'oud' })).data.mergeRequestAccept.errors, ['sha mismatch'])
  assert.equal((await state(q.p, q.iid)).state, 'opened')
  assert.deepEqual((await gql(ACCEPT, { ...q, sha: 'sha-401' })).data.mergeRequestAccept.errors, [])
  const s = await state(q.p, q.iid)
  assert.equal(s.state, 'merged')
  assert.ok(s.mergedAt)
  assert.equal((await muts()).length, 2) // the refused call is recorded too
})

test('mergeRequestAccept: MERGE_TRAIN puts the MR in the train', async () => {
  await reset()
  await gql(ACCEPT, { p: API, iid: '107', sha: 'sha-107', strategy: 'MERGE_TRAIN' })
  const s = await state(API, '107')
  assert.equal(s.state, 'opened')
  assert.equal(s.mergeTrainIndex, 0)
  assert.equal(s.mergeTrainCar.status, 'IDLE')
})

test('mergeRequestAccept: *_WHEN_CHECKS_PASS sets auto-merge, cancel_auto_merge clears it', async () => {
  await reset()
  await gql(ACCEPT, { p: API, iid: '105', sha: 'sha-105', strategy: 'ADD_TO_MERGE_TRAIN_WHEN_CHECKS_PASS' })
  let s = await state(API, '105')
  assert.deepEqual([s.autoMergeEnabled, s.autoMergeStrategy, s.mergeTrainCar], [true, 'add_to_merge_train_when_checks_pass', null])
  assert.equal((await rest('POST', `projects/${ENC}/merge_requests/105/cancel_auto_merge`)).status, 201)
  s = await state(API, '105')
  assert.deepEqual([s.autoMergeEnabled, s.autoMergeStrategy], [false, null])
  assert.equal((await rest('POST', `projects/${ENC}/merge_requests/105/cancel_auto_merge`)).status, 409) // not set any more
  assert.deepEqual((await muts()).slice(1), [
    { operation: 'REST', method: 'POST', path: `projects/${ENC}/merge_requests/105/cancel_auto_merge` },
    { operation: 'REST', method: 'POST', path: `projects/${ENC}/merge_requests/105/cancel_auto_merge` },
  ])
})

test('mergeRequestSetDraft and pipelineRetry change the MR', async () => {
  await reset()
  const draftQ = 'mutation($p: ID!, $iid: String!, $draft: Boolean!) { mergeRequestSetDraft(input: {projectPath: $p}) { errors mergeRequest { draft } } }'
  assert.deepEqual((await gql(draftQ, { p: API, iid: '103', draft: false })).data.mergeRequestSetDraft, { errors: [], mergeRequest: { draft: false } })
  assert.equal((await state(API, '103')).draft, false)
  const retryQ = 'mutation($id: CiPipelineID!) { pipelineRetry(input: {id: $id}) { errors pipeline { id status } } }'
  const id = 'gid://gitlab/Ci::Pipeline/501'
  assert.deepEqual((await gql(retryQ, { id })).data.pipelineRetry, { errors: [], pipeline: { id, status: 'RUNNING' } })
  assert.equal((await state('acme/infra', '501')).headPipeline.status, 'RUNNING')
  assert.deepEqual((await gql(retryQ, { id: 'gid://gitlab/Ci::Pipeline/9999' })).data.pipelineRetry.errors, ['pipeline not found'])
})

test('REST rebase: 202, no longer diverged, recorded as REST', async () => {
  await reset()
  assert.equal((await state(API, '105')).divergedFromTargetBranch, true)
  const res = await rest('PUT', `projects/${ENC}/merge_requests/105/rebase`)
  assert.equal(res.status, 202)
  assert.deepEqual(await res.json(), { rebase_in_progress: true })
  assert.equal((await state(API, '105')).divergedFromTargetBranch, false)
  assert.deepEqual(await muts(), [{ operation: 'REST', method: 'PUT', path: `projects/${ENC}/merge_requests/105/rebase` }])
  assert.equal((await rest('PUT', `projects/${ENC}/merge_requests/9999/rebase`)).status, 404)
})
