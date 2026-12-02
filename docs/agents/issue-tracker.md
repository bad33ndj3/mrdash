# Issue tracker: Local Markdown

Issues and specs for this repo live as markdown files outside the repo, in `~/.scratch/mrdash/<branch>/` (`<branch>` = the current git branch, e.g. `mrdash-prototype`). Earlier planning (spec, wayfinder map T1-T7) lives in `~/.scratch/mr-dashboard/`.

## Conventions

- One feature per directory: `~/.scratch/mrdash/<branch>/<feature-slug>/`
- The spec is `~/.scratch/mrdash/<branch>/<feature-slug>/spec.md`
- Implementation issues are one file per ticket at `~/.scratch/mrdash/<branch>/<feature-slug>/issues/<NN>-<slug>.md`, numbered from `01`, never a single combined tickets file
- Triage state is recorded as a `Status:` line near the top of each issue file, using the role strings from `triage-labels.md` (e.g. `Status: needs-triage`)
- Comments and conversation history append to the bottom of the file under a `## Comments` heading

## When a skill says "publish to the issue tracker"

Create a new file under `~/.scratch/mrdash/<branch>/<feature-slug>/` (creating the directory if needed).

## When a skill says "fetch the relevant ticket"

Read the file at the referenced path. The user will normally pass the path or the issue number directly.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a file with one **child** file per ticket.

- **Map**: `~/.scratch/mrdash/<branch>/<effort>/map.md` (the Notes / Decisions-so-far / Fog body).
- **Child ticket**: `~/.scratch/mrdash/<branch>/<effort>/issues/NN-<slug>.md`, numbered from `01`, with the question in the body. A `Type:` line records the ticket type (`research`/`prototype`/`grilling`/`task`); a `Status:` line records `claimed`/`resolved`.
- **Blocking**: a `Blocked by: NN, NN` line near the top. A ticket is unblocked when every file it lists is `resolved`.
- **Frontier**: scan `~/.scratch/mrdash/<branch>/<effort>/issues/` for files that are open, unblocked, and unclaimed; first by number wins.
- **Claim**: set `Status: claimed` and save before any work.
- **Resolve**: append the answer under an `## Answer` heading, set `Status: resolved`, then append a context pointer (gist + link) to the map's Decisions-so-far in `map.md`.
