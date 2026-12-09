# Development

See also [CONTRIBUTING.md](../CONTRIBUTING.md).

## Workflow

Work on a branch from `origin/main` and open a pull request on [bad33ndj3/mrdash](https://github.com/bad33ndj3/mrdash); do not push to `main`. CI must be green before merging. A `v*` tag publishes a release at once (not a draft).

## Commit identity

The repo is public and history is forever. Every commit (author, committer and `Co-authored-by` trailers) must use a GitHub noreply address: `git config user.email <id>+<name>@users.noreply.github.com` (GitHub shows yours under Settings > Emails). Do not name work projects or employers in commits, PR titles or PR descriptions. The `identity` job in CI checks all commits of a PR and fails on any other address.

## web/dist

`web/dist` is committed so `go build` works without Node. CI checks that it is up to date only when `web/src` or the Vite/Svelte config changes. A dependency bump (Dependabot) does not need a rebuilt `web/dist`: `release.yml` builds the frontend itself.

## Build from source

```sh
go build -o mrdash .                         # web/dist is in the repo, so this works right away
cd web && npm install && npm run build && cd .. && go build -o mrdash .   # after a frontend change
```

Trap: if `go build` says "compile: version ... does not match go tool version", then `GOROOT` points at a different Go than the `go` in your PATH (for example nix Go with a homebrew GOROOT). Use the Go that belongs to `GOROOT`, for example `/opt/homebrew/bin/go build -o mrdash .`.

## Tests

```sh
make test   # go test + node tests (frontend logic, fake GitLab)
make screenshots  # remake docs/screenshots/; run this after every UI change and commit the PNGs
make e2e    # builds frontend and binary, installs Playwright (first time), runs the browser tests
```

`make e2e` starts a fake GitLab (`e2e/fake-gitlab.mjs`, only `node:http`) and then `mrdash serve` pointed at it with `MRDASH_GRAPHQL_URL`. `glab` is never called (a `glab` that fails comes first in `PATH` as a tripwire) and `HOME`, `XDG_CONFIG_HOME` and `XDG_STATE_HOME` point to a temp directory, so real GitLab, `~/.config` and `~/.local/state` stay untouched. The fake GitLab records every mutation, so the tests can check that a dry run writes nothing and Apply writes exactly one mutation. Fixed test data: `e2e/fixtures.mjs`. Without `make`: `cd e2e && npx playwright test` (the `./mrdash` binary must already be built).

## How it works

- Loading in two phases, with at most 8 requests at a time. Phase 1: per project a light list of open MRs (iids), then all fields in parallel chunks of 10 (`first: $n` keeps each chunk under GitLab's complexity limit of 250). Then mrdash publishes a partial snapshot (`partial: true`): statuses and tabs are already right; topics, reviewer history and threads follow. Phase 2: notes (batches of 25), open threads (batches of 10) and merged MRs (four date windows per project, in parallel), then the full snapshot.
- GitLab timeouts: a busy project can make GitLab answer HTTP 503 "Request timed out". Reads then retry once after a short wait (backoff + jitter, through the shared rate limiter) with a smaller request: a paged list halves `first:` (not below 5), an iid batch (open chunk, notes, threads) splits in two. Writes never retry. A project that still fails gives one short warning; the others load (`retry.go`).
- Disk cache: every full load writes `$XDG_CACHE_HOME/mrdash/snapshot.json` (otherwise `~/.cache/mrdash/snapshot.json`; directory 0700, file 0600, temp file plus rename). At start mrdash shows it at once; `generatedAt` stays the time it was last checked, so the page shows "checked x min ago" until the first check. A check that changed an MR also writes the cache. The cache only counts for the same `projects` and `merged_days` (and the same user once known). Without a cache the first `/api/data` waits for the partial snapshot; after that it always returns the newest one during a load. A partial snapshot does not replace an existing cache (that one already has the topics). `?refresh=1` waits for a full load (one that already runs counts); `?poll=1` waits for a check that starts after the request. If either fails, the old snapshot stays and `sync` says what failed.
- Sync (`sync.go`): every read for the snapshot runs in one of two lanes, each one job at a time, side by side. `check` (`check.go`): one request per ~5 projects with a fingerprint of every open MR, then a re-read of each MR that differs (also what does not bump `updatedAt`: pipelines, merge status, resolved threads, merged or closed MRs). `full`: the two-phase load above. A check that cannot answer (no full snapshot, more than 100 open MRs in a project, more than 15 changes) waits for a full load. MRs re-read by a check or by `Fresh` after a full load started survive that load (`keepNewerLocked`). While a page listens the poller asks for a check every 30 s (`MRDASH_POLL_SECONDS`) and a full load every hour (`MRDASH_FULL_SECONDS`), the full load only when no check runs. A page that (re)connects gets a check at once.
- `/api/data` carries `partial` (open MRs only) and `sync`: `checkedAt`, `loadedAt`, `checking`/`loading` (since when that lane runs), `checkError`/`loadError`. Every `/api/events` message carries the same `sync`; `data: true` means the snapshot changed (`changed`: the refs). The header renders only that (`web/src/sync.js`).
- Measured against a real GitLab instance (5 projects, 81 open MRs, `MRDASH_TIMING=1` prints the time per query on stderr). Before: first usable page and full data both ~23 s (open query of 48 MRs in the largest project: 5-9 s one after the other, ~150 ms per MR at GitLab). After: with cache at once (<0.1 s); without cache 3.8-4.0 s to the partial snapshot and 11.5-15 s to everything. The semaphore (8) is not the bottleneck: with 16 processes it stayed 10.6-11.6 s, GitLab itself is the limit (mostly backend's merged MRs, 171 of them with 40 comments).
- Interactions, measured on real GitLab right after a full load (December 2026). The bottleneck was the dialog: its dry run read every MR fresh from GitLab, one after the other, two requests per MR, and each request waited up to 2 s for the rate limiter that the full load had emptied. Now the dialog plans from the snapshot and Apply checks the guard; clicks get a reserve in the limiter; requests go over one kept-open connection instead of a `glab` process each. Dialog for 5 MRs 22 s -> 0.05 s; for 1 MR 3.4 s -> 0.06 s; page open 3.4 s -> 0.15 s; Refresh 7.5 s -> 1.1 s; full load 13-14 s -> 9-11 s. Tabs, group by, filter, panel and selection were already local (7-106 ms). `e2e/tests/latency.spec.mjs` keeps the dialog under 300 ms with a 1.5 s GitLab and a starved limiter.
- Topics are local, per person, in `$XDG_CONFIG_HOME/mrdash/topics.json` (`{"project!iid": "topic"}`); nothing goes to GitLab. The first time, mrdash imports your own old topic comments (marker `<!-- mrdash:onderwerp -->`) once; after that comments are not read for topics. Share with `topics export` / `topics import`.
- Status: the first that applies of Merged, Draft, In merge train, Ready to merge, Pipeline failed, Conflict, Waiting for approval, Open threads, Pipeline running, Unknown. Auto-merge is no status but an extra label. Each check is computed on its own; `detailedMergeStatus` is only the last fallback ("Unknown").
- Primary reviewer of a codeowner group = the only reviewer who may approve in that group. Zero or more than one = "up for grabs".
- Bot authors (`service_account*`) are skipped.

## Known limits

- Topics on merged MRs only show within `merged_days`; the file keeps them longer.
- Reviewer history reads the first 100 activity notes per MR. A few old MRs in busy projects have more.
- Whether merge trains are on comes from `MRDASH_TRAIN_PROJECTS`; GraphQL does not expose that setting.
- The history parser reads "requested review from" and "removed review request for" (both checked on a real swap).
