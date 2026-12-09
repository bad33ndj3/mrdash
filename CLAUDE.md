# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

mrdash is a local MR-review dashboard for one team: who really reviews each GitLab MR, what each MR still needs, and how far a topic (a group of MRs) is. Every team member runs it on their own machine with their own `glab` login. GitLab is the source of truth for MRs; only topics are local per person (topics.json). No server, no database, and mrdash never stores a token: it borrows glab's login (in memory only).

Read `SPEC.md` (scope, "done when", out of scope) and `GLOSSARY.md` (domain terms) before changing behaviour. UI, CLI, README, MUTATIONS and the skill are English; SPEC.md and GLOSSARY.md stay Dutch (Casper's design notes).

## Branches

The only repo is `github.com/bad33ndj3/mrdash` (public); the old private `mrdash-dev` is archived. Never push to `main`: work on your own branch from `origin/main`, push it and open a PR on `bad33ndj3/mrdash`; CI must be green and the owner merges. Keep a branch current without rebasing: this repo has `pull.rebase=true`, so use `git fetch` + `git merge origin/main` (never a bare `git pull`). No force-push.

Commit identity: this repo is public, so every commit (author, committer, `Co-authored-by`) uses your GitHub noreply address (`<id>+<name>@users.noreply.github.com`). Set it per repo with `git config user.email`, because a global or per-directory config can hold a work address. Never name work projects, employers or colleagues in commits, PR titles or descriptions. The `identity` CI job fails a PR that breaks the first rule.

## Commands

Go: use `/opt/homebrew/bin/go`. The nix `go` on PATH clashes with the homebrew `GOROOT` ("compile: version ... does not match go tool version"). The Makefile already prefers homebrew Go; override with `make GO=...`.

```sh
make build     # npm run build in web/, then go build -o mrdash .
make test      # go test ./... plus node --test for web/src/*.test.js and e2e/fake-gitlab.test.mjs
make e2e       # build, then Playwright drives mrdash against a fake GitLab
make screenshots  # one PNG per view, light + dark, from the fake GitLab, into docs/screenshots/
./mrdash serve --open                       # http://127.0.0.1:7420
./mrdash view mine|review|people|topics|claimable|all   # JSON, for AI
```

- One Go test: `/opt/homebrew/bin/go test -run TestPlanGroupReviewer .`
- One JS unit test file: `node --test web/src/group.test.js`
- One e2e spec: `cd e2e && npx playwright test tests/actions.spec.mjs`
- Frontend dev with hot reload: run `./mrdash serve`, then `cd web && npm run dev` (Vite proxies `/api` to :7420).
- `web/dist` is committed and embedded with `go:embed`. After any change under `web/src`, rebuild it and commit the new `web/dist` too, or the binary serves the old frontend.

## Architecture

One Go package (`main`) plus a Svelte 5 + Vite frontend in `web/`.

```
GitLab  <-  direct.go: one shared HTTP client with glab's token (`glab config get token`, memory only;
           a 401 asks glab again once, then falls back to `glab api` per request)
        <-  gitlab.go (gql/post, rest, queries, 4 mutations, 2 REST writes)
limit.go   every GitLab request waits its turn in a token bucket shared by all mrdash processes
           ($XDG_STATE_HOME/mrdash/ratelimit.json, flock); HTTP 429 backs everyone off. Requests with
           an interactive(ctx) (clicks: Fresh, Plan.Run) may use a reserve that background leaves free.
        |
store.go   load() in two phases (max 8 requests at once): open MRs first (iid list, then fields in
           chunks of 10) -> snapshot `partial: true`; then notes (25/batch), threads (10/batch) and
           merged MRs (MRDASH_MERGED_DAYS) -> full snapshot. Fresh(ref) re-reads one MR before every write.
sync.go    two lanes, one job each, side by side: check (check.go, every open MR's fingerprint, 30 s) and
           full (load, 1 h). A click waits for a check that starts after it; full loads coalesce. Only while a
           page listens; diffCheck picks the MRs to re-read (fingerprint fpOf). SyncStatus says what runs.
events.go  GET /api/events (SSE): sync status on every change, data: true + refs when the snapshot changed.
lock.go    one serve per user ($XDG_STATE_HOME/mrdash/serve.lock); CLI view/copy ask it (cliSnapshot).
config.go  config.toml < MRDASH_* env < flags; Source per key; mrdash init / mrdash config.
cache.go   last full snapshot in $XDG_CACHE_HOME/mrdash/snapshot.json: served at start as `stale: true`.
        |
model.go   buildMR / statusOf: one status per MR, first that applies (statusOrder);
           codeowner groups from approval rules; reviewer history from notes.
topics.go  local topics (topics.json): applyTopics, one-time import, export/import/prune.
views.go   buildViews: the 5 tabs (mine, review, people, topics, claimable).
        |
actions.go Plan*: every write is a Plan (GraphQL mutation or REST call, guard, notice). Run() honours
           DryRun. planFor picks it by action name; Store.Do / Store.DoBulk = fresh read, plan, guard, run, audit.
audit.go   real writes append to $XDG_STATE_HOME/mrdash/audit.jsonl.
settings.go UI settings in $XDG_CONFIG_HOME/mrdash/settings.json.
main.go    CLI and `serve` share the same Plan functions; HTTP: GET /api/data, /api/settings,
           /api/audit, /api/copy, POST /api/action (one MR) and POST /api/bulk (a selection; no merge).
```

Rules that span files:

- **All GitLab writes go through a `Plan`.** GraphQL mutations: `setReviewersMutation`, `mergeAcceptMutation` (merge, merge train, auto-merge on), `setDraftMutation`, `pipelineRetryMutation`. REST (no GraphQL equivalent): `PUT .../rebase` and `POST .../cancel_auto_merge`, via `rest()`. `MUTATIONS.md` documents each. A new write needs a Plan, a `--dry-run` path, an audit entry and a line in `MUTATIONS.md`. `Plan.Run` is the only place that sends one; the CLI and `POST /api/action` pick the plan through `planFor`.
- **MR actions** (`MR.Can`, computed by `canOf`): a Plan refuses when its flag is false on the fresh MR. `merge`, `merge_train`, `automerge_on` carry the head sha as `Plan.Guard` (`retry`: the pipeline id); a request whose `guard` differs is refused. **AI agents never merge**: `mrdash merge` needs `--yes`, never run it or pass it.
- **`mergeRequestSetReviewers` uses `REPLACE`.** Always compute the full new reviewer list from a fresh MR (`store.Fresh`), never from the cached page. `claim`/`reviewer set` only drop other reviewers of the same codeowner group.
- **Topic** is local per person: `topics.go`, `$XDG_CONFIG_HOME/mrdash/topics.json` (`project path!iid` -> name), read on every use. Never write topics to GitLab (no comments, labels or description). Old `<!-- mrdash:onderwerp -->` comments are only read once, for the import while the file does not exist (`applyTopics`). Topic writes are a local Plan (`Plan.Local`): no audit line.
- **Status** is computed check by check; `detailedMergeStatus` is only the last fallback ("Onbekend"). Use `approvalState`/`approvalsLeft`, not `approvals_required` (a sum of rules). Status order is tested in `model_test.go`.
- Bot authors (`service_account*`) are skipped. Merge-train projects come from `MRDASH_TRAIN_PROJECTS` (GraphQL does not expose the setting).

## Testing and safety

- **CLI changed = update `.claude/skills/mrdash/SKILL.md` in the same commit.** `TestSkillCoversEveryCommand` (`skill_test.go`) fails when a command in `mrdash help` is missing from it. `make install-skill` symlinks the skill into `~/.claude/skills/mrdash`.
- **UI changed = run `make screenshots` and commit the PNGs in `docs/screenshots/`** with the change. They come from the fake-GitLab fixtures only: never commit screenshots of real MRs or colleagues (`SHOT_URL`/`SHOT_DIR` for a real-data set go outside the repo).

- `MRDASH_GRAPHQL_URL` sends all GraphQL to a fake GitLab (`e2e/fake-gitlab.mjs`) instead of GitLab. The e2e harness (`e2e/harness.mjs`) also isolates `XDG_CONFIG_HOME`, `XDG_STATE_HOME` and `XDG_CACHE_HOME`, so tests never touch real GitLab or the user's config.
- Against real GitLab: reading is fine everywhere. Test writes only on your own MRs, use `--dry-run` first, and never bulk-clean reviewers.
- Config (`config.go`): `$XDG_CONFIG_HOME/mrdash/config.toml` (`mrdash init` writes it, `mrdash config` shows it with sources, GET /api/config feeds the Settings tab). Precedence: default < file < `MRDASH_*` env < flag (`--addr`). `projects` is required, no built-in default. `loadConfig` also sets the globals `trainProjects`, `gitlabHost` and `fileRate`. Fixtures and docs use the made-up group `acme/`; the e2e harness writes a config.toml into its sandbox.
- `serve` answers only to loopback Host/Origin (`localonly.go`): no cross-site POSTs, no DNS rebinding.

## Agent skills

### Issue tracker

Local markdown in `~/.scratch/mrdash/<branch>/`, one file per issue. See `docs/agents/issue-tracker.md`.

### Triage labels

Default five roles (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`) as a `Status:` line. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
