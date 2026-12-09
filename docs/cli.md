# CLI

Every command prints JSON, so an AI agent can use it too.

```sh
./mrdash view mine|review|people|topics|claimable|all
./mrdash claim api!42 [--group "API Team"] [--dry-run]
./mrdash reviewer set api!42 --group "API Team" --user bob [--dry-run]
./mrdash reviewer handover api!42 --from sam --to anna [--dry-run]
./mrdash merge api!42 --dry-run          # look first; a real merge needs --yes and is for a human, never for an AI agent
./mrdash merge api!42 --train --yes      # join the merge train (only if GitLab offers it)
./mrdash automerge on|off api!42 [--dry-run]
./mrdash retry api!42 [--dry-run]        # retry the failed jobs of the pipeline
./mrdash rebase api!42 [--dry-run]
./mrdash ready api!42 [--dry-run]        # draft to ready, own MR only
./mrdash draft api!42 [--dry-run]        # back to draft, own MR only
./mrdash copy --person anna    # plain text: anna's open MRs, by status (same text as the Copy button)
./mrdash topic set infra!289 "dark mode" [--dry-run]    # local only; an empty name removes it
./mrdash topics export > my-topics.json         # share your topics
./mrdash topics import their-topics.json        # adds the ones you do not have
./mrdash topics prune [--dry-run]               # drop topics of closed or long-merged MRs
./mrdash copy --mr api!42 --mr infra!289    # plain text of exactly those MRs
# Bulk (max 50 MRs, JSON {plans, skipped, failed}); merging is never bulk:
./mrdash claim --mr api!1 --mr api!2 [--group G] [--dry-run]
./mrdash topic set --mr api!1 --mr api!2 "dark mode" [--dry-run]
./mrdash automerge on|off --mr api!1 --mr api!2 [--dry-run]
./mrdash retry --mr api!1 --mr api!2 [--dry-run]
```

- `<ref>` is `<last part of the project path>!<iid>`, or the full path, for example `acme/api!42`.
- `--group` is the name of an approval rule as GitLab gives it (see `mrdash view all`, field `groups`).
- `claim` and `reviewer set` make one person the only reviewer of that group: the other reviewers of the same group are removed, reviewers of other groups stay.
- `--dry-run` prints the GraphQL mutation and variables (or the REST call for rebase and auto-merge off) without writing.
- Every MR has a field `can` in `view` with what is allowed now (`merge`, `mergeTrain`, `autoMergeOn`, `autoMergeOff`, `retry`, `rebase`, `ready`, `draft`); an action that is not allowed is refused before anything goes to GitLab.
- `merge` without `--dry-run` refuses without `--yes`. **AI agents never merge; `mrdash merge` needs `--yes`.**
- Bulk (repeat `--mr`) works for `claim`, `topic set`, `automerge`, `retry` and `draft`; `merge --mr` refuses. `skipped` are MRs that cannot do it now, `failed` were refused by GitLab. Every successful write is in the audit log, per MR.

What each write sends to GitLab exactly, who gets a notification, how to undo it, and what mrdash never does: [MUTATIONS.md](../MUTATIONS.md). Every real write also goes into a local audit log: `mrdash audit` or the Audit log tab.

Settings: see [configuration.md](configuration.md).

## Agent skill

`.claude/skills/mrdash/SKILL.md` teaches Claude Code the CLI: read with `view`, write with `--dry-run` first, never merge. `mrdash skill > ~/.claude/skills/mrdash/SKILL.md` installs the copy that matches your binary; from a clone, `make install-skill` links it into `~/.claude/skills/mrdash`, so it works in every project.

## Running `serve`

```sh
./mrdash serve --open          # http://127.0.0.1:7420; visible at once from the cache, then live
```

The page is live: while a tab is open, `serve` asks GitLab for changes and pushes them to the page (server-sent events on `/api/events`). Changed rows light up softly; nothing jumps and an open panel stays open. The header shows what the server does: "Checked 12 s ago" (amber when older than 2 minutes), "Checking GitLab…", "Check failed" (the error as tooltip) or "Offline" when the page lost `serve`; "· reloading all…" while a full load runs beside it. A hidden tab stops the polling; coming back checks at once. "Refresh" compares every open MR with GitLab now (a few seconds) and never waits for a full load; "Full refresh" reads everything again, also merged MRs (about a minute; a second click joins the one that runs).

What `serve` asks GitLab while a tab is open (none while no tab is open):
- every 30 s, a check: a fingerprint of every open MR (also what does not change `updatedAt`: a pipeline, merge status, a resolved thread), then only the MRs that differ are read again in full. GitLab allows 250 complexity points per query and a project costs 43, so one request covers 5 projects (halved when GitLab still refuses). Up to 40 changed MRs stay a check; more is a full load;
- every hour, a full load, which also refreshes the merged MRs. It runs beside the checks, never instead of them.
That is about 2 requests a minute per 5 projects, plus the MRs that changed.

Only one `serve` runs per user: a second one says `already running on …` and stops (lock in `$XDG_STATE_HOME/mrdash/serve.lock`). `mrdash view` and `mrdash copy` ask the running `serve` (one check) instead of loading everything themselves. All mrdash processes of a user share one rate limit on GitLab: 30 requests a minute with a burst of 60 (a full load needs ~45), and back off on HTTP 429 (1 s up to 64 s). Background polls and loads leave the last 15 tokens for clicks, so an action never queues behind them. `MRDASH_RATE_PER_MIN`, `MRDASH_RATE_BURST` and `MRDASH_RATE_RESERVE` change it; a rate of `0` turns it off.

My MRs and To review are sorted by what needs doing now: ready to merge first, drafts and merged MRs last.
Tabs: My MRs, To review, By person, By topic, Up for grabs, Audit log. Click an MR open for groups, reviewers, topic and history. In By person, "Copy" copies all open MRs of that person as text (by status, with link and title) to the clipboard.
Every write first shows what goes to GitLab; only "Apply" writes.
