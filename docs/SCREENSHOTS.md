# Screenshots

Every view, light and dark. Made with `make screenshots` against the fake GitLab (`e2e/fake-gitlab.mjs`): made-up people and MRs, never real ones. Run it after every UI change and commit the PNGs.

| View | Light | Dark |
|---|---|---|
| **My MRs**: your open MRs, what needs doing first on top, drafts folded into one line. | ![](screenshots/01-mijn-mrs-light.png) | ![](screenshots/01-mijn-mrs-dark.png) |
| **My MRs by status**: each group a full row with its count; drafts start folded. | ![](screenshots/02-mijn-mrs-per-status-light.png) | ![](screenshots/02-mijn-mrs-per-status-dark.png) |
| **Detail panel**: only the actions GitLab allows now, threads per person, reviewers per codeowner group. | ![](screenshots/03-detail-paneel-light.png) | ![](screenshots/03-detail-paneel-dark.png) |
| **Selection**: tick MRs (shift-click for a range); the action bar works on all of them. | ![](screenshots/04-selectie-light.png) | ![](screenshots/04-selectie-dark.png) |
| **To review**: MRs where you are a reviewer, or could pick one up. | ![](screenshots/05-te-reviewen-light.png) | ![](screenshots/05-te-reviewen-dark.png) |
| **By person**: what each reviewer has open; one copy button per person. | ![](screenshots/06-per-persoon-light.png) | ![](screenshots/06-per-persoon-dark.png) |
| **By topic**: how far each group of MRs is, as a status bar. | ![](screenshots/07-per-onderwerp-light.png) | ![](screenshots/07-per-onderwerp-dark.png) |
| **Up for grabs**: MRs without a primary reviewer that you may claim. | ![](screenshots/08-op-te-pakken-light.png) | ![](screenshots/08-op-te-pakken-dark.png) |
| **Confirmation**: every write is a dry run first; it says who GitLab mails. | ![](screenshots/09-bevestiging-light.png) | ![](screenshots/09-bevestiging-dark.png) |
| **Audit log**: every real write, newest first. | ![](screenshots/10-auditlog-light.png) | ![](screenshots/10-auditlog-dark.png) |
| **Settings**: the effective config, read-only, and where each value comes from. | ![](screenshots/11-settings-light.png) | ![](screenshots/11-settings-dark.png) |
| **Zoomed in: the list** grouped by status, with an open panel. | ![](screenshots/hero-list-light.png) | ![](screenshots/hero-list-dark.png) |
| **Zoomed in: bulk** three MRs selected, one dry run, the ones that cannot are named. | ![](screenshots/hero-bulk-light.png) | ![](screenshots/hero-bulk-dark.png) |
