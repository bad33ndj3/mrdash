# Contributing

Small, focused pull requests are welcome. For a bigger change, open an issue first.

- Read `SPEC.md` (scope; in Dutch) and `GLOSSARY.md` (domain terms) before changing behaviour.
- `make test` must pass; `make e2e` for UI or server changes. Tests run against a fake GitLab (`e2e/fake-gitlab.mjs`), never a real one.
- Changed something under `web/src`? Run `make build` and commit the rebuilt `web/dist`: the binary embeds it, and `go install` uses what is committed.
- Changed the UI? Run `make screenshots` and commit the PNGs. Use only the fake-GitLab fixtures: never commit screenshots of real MRs or people.
- Changed the CLI? Update `.claude/skills/mrdash/SKILL.md` (`TestSkillCoversEveryCommand` checks it).
- A new GitLab write needs a `Plan`, a `--dry-run` path, an audit entry and a line in `MUTATIONS.md`.

By contributing you agree that your contribution is licensed under the MIT license.
