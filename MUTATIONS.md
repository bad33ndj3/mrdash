# What mrdash writes to GitLab

mrdash reads a lot and writes little. There are exactly **four** GraphQL mutations (constants in `gitlab.go`: `setReviewersMutation`, `mergeAcceptMutation`, `setDraftMutation`, `pipelineRetryMutation`; `mergeAcceptMutation` serves merge, merge train and auto-merge on) plus **two** REST calls (rebase and auto-merge off; GitLab has no GraphQL mutation for them, `rest()` in `gitlab.go`). Every write goes through one `Plan` (`actions.go`), so what is written here is also what `--dry-run` and the confirmation dialog show. `Plan.Run` is the only place that sends anything.

**AI agents never merge; `mrdash merge` needs `--yes`.** `mrdash merge` (also with `--train`) refuses without `--yes`, and `--yes` is for a human.

Everything runs with your own `glab` login: in GitLab the action is in your name. There is no token in mrdash.

## Per action

| Action | UI | CLI | Mutation or REST |
|---|---|---|---|
| Claim | Claim button | `mrdash claim <ref>` | `mergeRequestSetReviewers` |
| Set reviewer (group) | Make sole reviewer | `mrdash reviewer set <ref> --group G --user U` | `mergeRequestSetReviewers` |
| Hand over | Hand over | `mrdash reviewer handover <ref> --from X --to Y` | `mergeRequestSetReviewers` |
| Remove reviewer (`remove`) | Remove | `mrdash reviewer remove <ref> --user X` | `mergeRequestSetReviewers` |
| Set topic (`topic`) | Set topic | `mrdash topic set <ref> <name>` | none: only the local file `topics.json` |
| Remove topic | Remove topic | `mrdash topic set <ref> ""` | none: only the local file |
| Merge (`merge`) | Merge | `mrdash merge <ref> --yes` | `mergeRequestAccept` without strategy |
| Merge train (`merge_train`) | Add to merge train | `mrdash merge <ref> --train --yes` | `mergeRequestAccept`, strategy `MERGE_TRAIN` |
| Auto-merge on (`automerge_on`) | Auto-merge on | `mrdash automerge on <ref>` | `mergeRequestAccept`, strategy `*_WHEN_CHECKS_PASS` |
| Auto-merge off (`automerge_off`) | Auto-merge off | `mrdash automerge off <ref>` | REST `POST .../cancel_auto_merge` |
| Restart pipeline (`retry`) | Retry failed jobs | `mrdash retry <ref>` | `pipelineRetry` |
| Rebase (`rebase`) | Rebase | `mrdash rebase <ref>` | REST `PUT .../rebase` |
| Draft to ready (`ready`) | Mark as ready | `mrdash ready <ref>` | `mergeRequestSetDraft` |
| Back to draft (`draft`) | Mark as draft | `mrdash draft <ref>` | `mergeRequestSetDraft` |

The names in brackets are the `action` in `POST /api/action` and in the audit log. `mrdash onderwerp set` still works as an alias of `mrdash topic set`.

There is no separate "remove reviewer" action. A reviewer only disappears as a side effect of claim, set reviewer or hand over (see below).

### Reviewers: `mergeRequestSetReviewers`

```graphql
mutation($p: ID!, $iid: String!, $users: [String!]!) {
 mergeRequestSetReviewers(input: {projectPath: $p, iid: $iid, reviewerUsernames: $users, operationMode: REPLACE}) {
  errors mergeRequest { reviewers { nodes { username } } } } }
```

Variables: `p` = project path (for example `acme/web`), `iid` = MR number as text, `users` = the **full** new reviewer list. `REPLACE` means GitLab replaces the whole list. So just before the write, mrdash reads the MR again and computes the list:

- **Claim / set reviewer**: the chosen person is added. The other reviewers of the same codeowner group are removed, except anyone who also covers another codeowner group that is not approved yet. Reviewers of other groups stay. In a project without codeowners (group "Anyone") nobody is removed.
- **Hand over**: `from` is removed, `to` is added. The rest stays.
- Claiming your own MR and handing an MR over to its author are refused before anything goes to GitLab.

Example (recorded by the e2e test, `e2e/tests/actions.spec.mjs`):

```json
{ "p": "acme/web", "iid": "201", "users": ["sam"] }
```

### Topic: no GitLab write

A topic is local, per person: `$XDG_CONFIG_HOME/mrdash/topics.json` (else `~/.config/mrdash/topics.json`, file 0600), a JSON object `{"<project path>!<iid>": "<topic>"}`. Setting or removing a topic only changes that file: no GitLab call, no mail, no audit line. The dialog says "Save on this computer?" and "nothing goes to GitLab". Merged and closed MRs stay in the file (topic history); `mrdash topics prune` drops the ones mrdash no longer reads.

One-time import: older mrdash versions wrote a comment `Topic: <name>` (or `Onderwerp: <name>`) with the hidden marker `<!-- mrdash:onderwerp -->`. As long as `topics.json` does not exist, the first full load without errors copies **your own** newest marker comment per MR into the file, then creates it. After that mrdash never reads comments for topics again. Existing comments stay in GitLab: mrdash never deletes them.

Sharing: `mrdash topics export > topics.json` and `mrdash topics import <file>` (adds the topics you do not have yet; yours stay).

### MR actions: when is it allowed (`can`)

Every MR in `/api/data` and `mrdash view` has `can` (`canOf` in `model.go`). A Plan refuses with an error message if the matching flag on the **fresh** MR is not true, so the buttons only show what works, and the server checks once more.

| Flag | True when |
|---|---|
| `merge` | status "Ready to merge", no `merge_train` available, project without merge train, auto-merge off, `canMerge` |
| `mergeTrain` | status "Ready to merge", `merge_train` available, `canMerge` |
| `autoMergeOn` | open, not a draft, not ready, not in the train, auto-merge off, `canMerge`, and GitLab offers `merge_when_checks_pass` or `add_to_merge_train_when_checks_pass` |
| `autoMergeOff` | auto-merge on, not in the train, `canMerge` |
| `retry` | pipeline failed, pipeline id known, `pushToSourceBranch` |
| `rebase` | open, behind the target branch, no conflict, no rebase running, `pushToSourceBranch` |
| `ready` | draft and `updateMergeRequest`; the Plan also demands that you are the author |
| `draft` | open, not a draft, not in the merge train, and `updateMergeRequest`; the Plan also demands that you are the author |

A merged or closed MR has everything `false`.

### Protected against a changed MR (`guard`)

The dialog's dry run is planned from the snapshot that live refresh keeps current, so it shows at once and asks GitLab nothing. Apply then reads the MR fresh from GitLab, plans again and compares the `guard` (`plan.guard` of the dry run, sent back as `guard` in `POST /api/action`):

- The guard is `w:` plus a digest of exactly what the write would send (mutation and variables, or the REST call). Reviewer order does not count.
- So a new commit (the head sha is in `merge`, `merge_train` and `automerge_on`; GitLab itself also refuses a moved branch), a new pipeline (`retry`), another auto-merge strategy or another reviewer list all change the guard.

If the fresh guard differs, mrdash writes nothing and answers HTTP 409 with "The MR changed since you looked. Check the new plan and apply again.", plus the fresh `plan` and `mr`. The page shows that new plan and asks again. The CLI sends no guard and always plans from a fresh read, also for `--dry-run`.

### Merge, merge train and auto-merge on: `mergeRequestAccept`

```graphql
mutation($p: ID!, $iid: String!, $sha: String!, $strategy: MergeStrategyEnum) {
 mergeRequestAccept(input: {projectPath: $p, iid: $iid, sha: $sha, strategy: $strategy}) {
  errors mergeRequest { state } } }
```

Variables: `p`, `iid`, `sha` (head sha) and optionally `strategy`:

- without `strategy`: merge now (`merge`).
- `MERGE_TRAIN`: join the merge train (`merge_train`, only if GitLab offers that strategy).
- `ADD_TO_MERGE_TRAIN_WHEN_CHECKS_PASS` or `MERGE_WHEN_CHECKS_PASS`: auto-merge on (`automerge_on`). mrdash picks the first if GitLab offers it (projects with a merge train), otherwise the second.

```json
{ "p": "acme/data", "iid": "401", "sha": "sha-401" }
```

What GitLab shows: the MR is merged (system note "merged"), is in the merge train, or gets "auto-merge on" (the MR shows that it merges when the checks pass).
Mail: see "Who gets a notification".
Undo: **a merge cannot be undone** (only with a revert MR in GitLab). Joining the merge train: take the MR out of the train in GitLab. Auto-merge on: turn it off (below).

### Auto-merge off: REST `cancel_auto_merge`

`POST /projects/:id/merge_requests/:iid/cancel_auto_merge`, with `:id` the URL-encoded project path (`acme%2Fapi`). GitLab answers 201; 409 if auto-merge is not on. GraphQL has no mutation for this. Sent with `glab api <path> -X POST`. An MR that is already in the merge train is not covered (`can.autoMergeOff` is then `false`).
Undo: auto-merge on.

### Restart pipeline: `pipelineRetry`

```graphql
mutation($id: CiPipelineID!) { pipelineRetry(input: {id: $id}) { errors pipeline { id status } } }
```

`id` = the GraphQL id of the head pipeline (`gid://gitlab/Ci::Pipeline/...`). GitLab restarts the **failed jobs**; passed jobs stay.
Undo: not needed; the pipeline just runs.

### Rebase: REST `rebase`

`PUT /projects/:id/merge_requests/:iid/rebase` (GitLab answers 202 `{"rebase_in_progress":true}`; the rebase then runs in the background). Only if the MR is behind the target branch and has no conflict. GraphQL has no mutation for this. The branch gets a new commit and so a new pipeline; if the project has "remove approvals on new commits" on, the approvals are removed (a project setting, not mrdash).
Undo: not possible.

### Draft to ready: `mergeRequestSetDraft`

```graphql
mutation($p: ID!, $iid: String!, $draft: Boolean!) {
 mergeRequestSetDraft(input: {projectPath: $p, iid: $iid, draft: $draft}) { errors mergeRequest { draft } } }
```

For this action mrdash sends `draft: false`. Only the author does this (the Plan otherwise refuses with "only the author marks an MR as ready"). What GitLab shows: the "Draft:" prefix disappears from the title, system note "marked this merge request as ready".
Undo: Mark as draft (below).

### Back to draft: `mergeRequestSetDraft`

The same mutation with `draft: true`. Only the author does this (the Plan otherwise refuses with "only the author marks an MR as draft"), only on an open MR that is not a draft and not in the merge train. What GitLab shows: the title gets the "Draft:" prefix, system note "marked this merge request as draft". An MR in draft cannot be merged, so auto-merge waits until it is ready again.
Undo: Mark as ready.

## Bulk

On a selection of MRs you can run six actions at once: `claim`, `topic` (local), `automerge_on`, `automerge_off`, `retry` and `draft`. Everything else (merge, merge train, rebase, ready, set reviewer, hand over) is refused in bulk with "this action cannot run in bulk". **Merging is never bulk**: you choose to merge per MR.

- UI and API: `POST /api/bulk` with `{action, refs, topic, group, guards, dryRun}`. The page does a dry run first and shows one confirmation dialog for the whole selection; "Apply" sends one `POST /api/action` per planned MR (three at a time) with its `guard`. The API also takes `dryRun: false` with `guards` = `{ref: plan.guard}`. At most 50 MRs at a time.
- CLI: repeat `--mr`, for example `mrdash retry --mr a!1 --mr b!2 [--dry-run]`.
- A dry run in `serve` plans from the snapshot (no GitLab read). A real run, and the CLI, reads each MR separately (`Fresh`), plans (the same `Plan*` functions as for one MR), checked against its `guard` and run one after the other. One MR that cannot or fails does not stop the rest.
- Answer: `{plans, skipped, failed}`. `plans` has one plan per MR that can do it (dry run) or for which it was tried (real run). `skipped` (`{ref, reason}`) cannot do the action now: unknown MR, `can` does not allow it, claiming your own MR. `failed` (`{ref, error}`) is a real run that GitLab or the guard refused.
- Every successful real write goes into the audit log per MR, exactly as with a single action. A dry run writes nothing.
- Who GitLab mails is in `notice` per plan; with bulk claim that can be many mails (bulk topic sends none: it is local). Never remove reviewers in bulk.

## What GitLab shows

- **Reviewers**: a system note in the MR timeline, in your name. Text: `requested review from @x` for an added reviewer (for more: `requested review from @a, @b, and @c`) and `removed review request for @x` for a removed one. mrdash reads back exactly these two sentences for the history. The reviewer list in the sidebar changes along.
- **Topic**: nothing; it only lives in your `topics.json`.
- **MR actions** (merge, train, auto-merge, ready, draft, rebase, pipeline): see the section of the action above.
- The description, labels, assignees and approvals of the MR stay as they were (except what a rebase does to approvals, see above).

## Who gets a notification

mrdash never sends mail itself. GitLab does, based on each person's notification settings. Every Plan has a `notice` (one sentence) that the confirmation dialog shows. Source: the GitLab documentation, <https://docs.gitlab.com/user/profile/notifications/> (read, not tested with a real mailbox):

- **Merged**: followers and participants get the "Merged" notification.
- **Set to auto-merge**: this also applies to auto-merge on and to joining the merge train. Followers and participants get "Set to auto-merge".
- **Marked as ready** (draft to ready): followers and participants get the notification.
- **Marked as draft**: not in GitLab's notification list, so normally no mail; only the system note.
- **Auto-merge off, restart pipeline and rebase**: not in the list, so no mail. Pipeline mails only go to whoever started the pipeline.
- **Reviewers change** (claim, set reviewer, hand over): row "Reviewers are changed". The new reviewer gets a mail, and the documentation says: "Also sent to the previous reviewer." So a **removed reviewer does get a mail**.
- **Topic**: local, so nobody gets a mail.

"Based on their settings" means that someone who turned notifications off gets nothing.

## Undo

Existing system notes and sent mails never go away. You can put the state back, though. The audit log (below) keeps `before` and `after`.

| Action | Put back |
|---|---|
| Claim | `mrdash reviewer set <ref> --group G --user <previous reviewer>` (removes you), or `reviewer handover --from you --to <previous>`, or the sidebar in GitLab |
| Set reviewer | set the previous person with `reviewer set`, or change the list in GitLab |
| Hand over | `mrdash reviewer handover <ref> --from <new> --to <old>` |
| Remove reviewer | `mrdash reviewer set <ref> --group G --user <removed reviewer>`, or the sidebar in GitLab |
| Set topic | `mrdash topic set <ref> "<old name>"` (local) |
| Merge | not possible; only a revert MR in GitLab |
| Merge train | take the MR out of the train in GitLab |
| Auto-merge on | `mrdash automerge off <ref>` |
| Auto-merge off | `mrdash automerge on <ref>` |
| Restart pipeline, rebase | not needed / not possible |
| Draft to ready | Mark as draft |
| Back to draft | Mark as ready |
| Remove topic | `mrdash topic set <ref> "<old name>"` (local) |

## Dry run and confirmation

- **CLI**: `--dry-run` computes the plan, prints ref, summary, mutation and variables as JSON and sends **nothing** to GitLab. Without `--dry-run` the command runs at once, except `mrdash merge` (also `--train`): it refuses without `--yes` and says you must look with `--dry-run` first.
- **Web page**: every button first sends a dry run (`POST /api/action` with `dryRun: true`). The dialog "Send to GitLab?" shows the summary, the `notice` (who GitLab mails), for reviewers the new list. For a topic the dialog is "Save on this computer?". Apply also sends `guard` (see above). Only **Apply** sends the same action without `dryRun`; Cancel, a click outside the dialog and doing nothing write nothing.
- mrdash reads the MR again from GitLab just before each plan. If someone changes the reviewers between the dialog and the click, the plan that runs is based on the newest list and can differ from what the dialog showed. After a real write mrdash reads the MR once more, so the page shows the result.
- The e2e test (`make e2e`) proves this against a fake GitLab: a dry run gives zero mutations, Apply exactly one.

## Local audit log

Every **successful, real** write goes into `audit.jsonl` as one line:

- Path: `$XDG_STATE_HOME/mrdash/audit.jsonl`, otherwise `~/.local/state/mrdash/audit.jsonl` (directory 0700, file 0600).
- Fields: `time` (RFC 3339), `user`, `ref`, `action` (`claim`, `set`, `handover`, `remove`, `merge`, `merge_train`, `automerge_on`, `automerge_off`, `retry`, `rebase`, `ready`, `draft`), `summary`, `before`, `after` (reviewer list or a short state such as `draft` and `auto-merge off`).
- A dry run and a failed write write nothing. If writing the log itself fails, the GitLab action stays and mrdash reports the error in the log or on stderr.
- Read: `mrdash audit [--n 50]` (JSON, newest first), `GET /api/audit` (last 200) and the **Audit log** tab.
- It is a local file per computer and no proof towards GitLab: whoever edits the file edits the log.

## What mrdash never does

mrdash has no code for, and so never calls:

- approve or withdraw an approval
- close or reopen an MR, or put an MR on draft
- delete a branch
- change the title or description of an MR
- add or remove labels
- change assignees
- resolve or reopen threads, or reply to a thread
- push
- change other people's comments, and never delete any comment
- touch anything outside the actions in the table above

**AI agents never merge; `mrdash merge` needs `--yes`.** That is up to a human; the skill `.claude/skills/mrdash/SKILL.md` tells agents the same.

For the proof see `gitlab.go`: the six mutation constants and the function `rest()`, and `Plan.Run` in `actions.go` is the only place that sends one. All other GraphQL calls are queries (reading).
