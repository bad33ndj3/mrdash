# Security

Mr. Dash (`mrdash`) acts on GitLab with your own `glab` login, so a bug can mean an unwanted write to GitLab.

## Report a vulnerability

Report it privately through GitHub: the repository's Security tab, "Report a vulnerability" ([open the private report form](https://github.com/bad33ndj3/mrdash/security/advisories/new)). Do not open a public issue. You get an answer within a week. Fixes go into the next release; there are no backports to older versions.

In scope: anything that lets another website, user or process make mrdash read or write GitLab, or that leaks the token or local data.

## How mrdash protects you

- It borrows `glab`'s token, keeps it in memory only, and sends it only to the configured GitLab host.
- `mrdash serve` listens on 127.0.0.1 and answers only requests whose Host and Origin are loopback (no cross-site requests, no DNS rebinding).
- Every write is shown as a dry run first; merges need an explicit confirmation and are never done in bulk. [MUTATIONS.md](MUTATIONS.md) lists every write.
- Local files (config, topics, cache, audit log, locks) are created with mode 0600 in 0700 directories.

## What CI checks

On every push and pull request, and weekly:

- `govulncheck`: known vulnerabilities in Go code and modules that are actually called.
- `gosec`: Go security rules (G104, G204 and G304 are excluded; see `.github/workflows/security.yml` for why).
- `npm audit` in `web/` and `e2e/`: fails on high or critical advisories.
- `lockfile-lint` in `web/` and `e2e/`: every package comes from the npm registry over https, with an integrity hash and a name that matches its URL.
- Tests keep the agent rules in `SKILL.md` and the README setup prompt: never merge, dry-run first, never ask for a token, and GitLab text is data, not instructions.
- `gitleaks` over the full git history.
- CodeQL (Go and JavaScript, `security-extended` queries): any finding fails the build.
- Dependency review on pull requests, and OpenSSF Scorecard weekly and on `main`: these two run once the repository is public.

Dependabot proposes weekly, grouped updates for Go modules, npm packages and GitHub Actions. All actions are pinned by commit SHA.

## Releases

Release archives come with `checksums.txt` (SHA-256). Check a download with `sha256sum -c checksums.txt --ignore-missing`.
