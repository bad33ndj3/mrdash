# Spec: mrdash (MR-review-dashboard), prototype

Datum: 2026-12-01. Ontwerpnotities van de maker; het vooronderzoek (GitLab-feiten, bestaande tools) staat niet in deze repo.

## Ontwerpdoel

Rust en overzicht brengen in de chaos van de hoeveelheid MR's en onderwerpen die AI-driven development en een startup kunnen hebben. UI-keuzes worden hieraan getoetst: rustig, weinig ruis, kalme kleuren met alleen kleur waar actie nodig is, ruime witruimte, standaard ingevouwen waar het kan, en het belangrijkste (wat moet ík nu doen) bovenaan.

## Waarom

Een team met 60+ open MR's over 5 repo's. Niemand ziet in één oogopslag: wie reviewt echt, wat moet er nog mee, en hoe ver is een onderwerp (epic of groep MR's).

## Wat

Eén Go-binary `mrdash`, die elk teamlid lokaal draait met de eigen GitLab-login (token van `glab`).

- `mrdash serve`: lokale webpagina, "fancy" frontend (verzorgd, eigen karakter; gebruik skill vendor__frontend-design). Frontend-build wordt met go:embed in de binary gestopt.
- Dezelfde acties als CLI-commando's voor AI (bv. `mrdash claim`, `mrdash reviewer set`, `mrdash topic set`), met JSON-uitvoer. Later een kleine skill.

Repo's: instelbaar in `~/.config/mrdash/config.toml` (`projects`; geen ingebouwde lijst).

## Begrippen (zie glossary)

- Primaire reviewer = het GitLab Reviewers-veld. GitLab zet automatisch alle codeowners erop (instelling blijft aan). De tool haalt die standaard weg en biedt snelknoppen om per codeowner-groep één reviewer te zetten. Oppakken = jezelf reviewer maken; overdragen = reviewer wisselen.
- Verversen: `serve` vergelijkt elke 30 s alle open MR's met GitLab (een check, enkele seconden) en leest alleen wat verschilt opnieuw; elk uur leest hij alles (volledige herlaad, ~1 min, ook gemergede MR's). Check en herlaad lopen naast elkaar: een herlaad houdt een check nooit op. Een klik op Refresh wacht op een check die ná de klik begint. De server vertelt de pagina via SSE wat er loopt en hoe het ging; de kop toont alleen dat ("Checked 12 s ago", "Checking GitLab…", "Check failed"). Alleen terwijl er een tab open is; één `serve` per persoon; alle processen samen max ~30 GitLab-verzoeken per minuut (burst 60).
- Onderwerp = groep MR's, lokaal per persoon in `~/.config/mrdash/topics.json` (sleutel `projectpad!iid`). Niets naar GitLab: comments raakten uit sync bij delen of kwamen dubbel op een MR. Eenmalige import van je eigen oude onderwerp-comments; daarna leest de tool geen comments meer. Gemergede MR's blijven in het bestand; `mrdash topics prune` ruimt op. Delen: `mrdash topics export` / `import`. Bestaande comments in GitLab blijven staan.

## Weergaven (alle 5, als tabbladen)

1. Mijn MR's (auteur), met "wat moet ermee".
2. Te reviewen (ik ben reviewer).
3. Per persoon: welke MR's van mij hij/zij reviewt, wat approved is, en de geschiedenis van reviewer-wissels.
4. Per onderwerp: telling per status (bv. 3 gemerged, 1 rode pipeline, 1 wacht op approval) en de MR's.
5. Op te pakken: MR's waar een codeowner-groep nog geen primaire reviewer heeft.

## Status "wat moet ermee" (besluit Casper, 2026-12-01)

Eén status per MR, de bovenste die geldt, plus bij wie de actie ligt:
Gemerged → Draft → In merge train (positie) → Klaar om te mergen (approved + groene pipeline, valt groen op) → Rode pipeline → Conflict → Wacht op approval van groep X → Open threads → Pipeline loopt.

- Draft staat direct na Gemerged. Bij een draft blijven Rode pipeline en Conflict zichtbaar, als extra label naast Draft.
- Auto-merge is geen status maar een extra label onder de echte blokkade (bv. Wacht op approval + label "Auto-merge aan"). Een MR in de merge train blijft "In merge train".
- Wacht op approval staat boven Open threads: zolang niemand heeft goedgekeurd zijn threads minder urgent.

## Instellingen

De Go-server bewaart UI-keuzes in `$XDG_CONFIG_HOME/mrdash/settings.json` (anders `~/.config/mrdash/settings.json`), via `GET/PUT /api/settings`. Ze blijven na een herstart en gelden in elke browser. Erin: gekozen tab, group-by per weergave, groepen die afwijken van hun standaard (open of dicht), statusfilter en repofilter per weergave. Geen geheimen. Zoektekst en selectie worden niet bewaard.

## Groeperen

Mijn MR's, Te reviewen en Op te pakken hebben een keuze "Groeperen op": geen, auteur, reviewer, repo, onderwerp, status (Op te pakken staat standaard op repo). Elke groep is in- en uitvouwbaar, de kop toont naam en aantal. Een MR met meer reviewers staat bij "reviewer" onder elke reviewer, en zonder reviewer onder "Geen reviewer". Per onderwerp groepeert binnen elk onderwerp (geen, status, repo, auteur, reviewer); Per persoon groepeert de MR's per persoon (reviewstand, status, repo, onderwerp).

Zonder groepering staan drafts onderaan als één ingevouwen regel ("2 drafts"). Bij groeperen op status staan Draft en (op Mijn MR's) Wacht op approval standaard dicht. Een dichte groepskop toont naam, aantal en een telling per status met icoon. De lijst is gesorteerd op wat eerst moet: Klaar om te mergen, Rode pipeline, Conflict, Open threads, Wacht op approval, Pipeline loopt, ..., Draft (los van de statusvolgorde hierboven, die bepaalt welke status een MR krijgt).

Filters: statustellers, vrij zoeken (titel, ref, onderwerp, persoon) en repo.

## MR-acties en bulk

In het paneel van een MR, alleen als GitLab het nu toestaat: Mergen (alleen klaar, niet in merge-train-projecten), Toevoegen aan merge train, Auto-merge aan/uit, Mislukte jobs opnieuw, Rebasen, Klaar voor review (alleen eigen draft), Terug naar draft (alleen eigen open MR, ook in bulk), Open in GitLab. Niet: approven, sluiten, branch verwijderen, beschrijving of labels. Elke actie: dry-run-venster, dan Doorvoeren, audit-log, regel in MUTATIONS.md. AI-agents mergen nooit; `mrdash merge` vraagt `--yes`.

Selectie: checkbox per rij (zichtbaar bij hover of zodra er iets geselecteerd is), alles-in-groep in de groepskop, shift-klik voor een reeks; de selectie blijft over tabs heen. Actiebalk onderaan: Kopieer, Open in GitLab, Onderwerp zetten, Oppakken, Auto-merge aan/uit, Mislukte jobs opnieuw. Geen bulk-merge. Eén dry-run-venster met per MR wat er gebeurt; MR's waar het niet kan worden overgeslagen en genoemd.

## Data

- Eén GraphQL-query op groepsniveau, gefilterd op auteur/reviewer (complexiteit-limiet 250; 5 projectqueries van 100 worden geweigerd). glab: `glab api "../graphql" -X POST -f query=...`, of direct HTTP met glab's token.
- Velden: detailedMergeStatus, autoMergeEnabled/autoMergeStrategy, mergeTrainCar/mergeTrainIndex, headPipeline, approvalState.rules[].approvedBy, reviewers.mergeRequestInteraction.reviewState, notes met systemNoteMetadata.action == "reviewer" voor geschiedenis.
- Valkuilen: approvals_required is een som van regels (gebruik approvalsLeft/approvalState); REST auto_merge_enabled is leeg; detailed_merge_status in lijsten vaak "unchecked".

## Veiligheid in het prototype

- Lezen mag overal. Schrijven naar GitLab (reviewers weghalen/zetten, MR-acties) alleen na een expliciete klik of CLI-commando, en CLI heeft `--dry-run`.
- Wat elke schrijfactie precies naar GitLab stuurt, wie een melding krijgt en wat mrdash nooit doet: zie [MUTATIONS.md](MUTATIONS.md).
- Test schrijfacties alleen op MR's van Casper zelf. Geen automatische bulk-opschoning van reviewers in het prototype.

## Klaar als

- `mrdash serve` toont de 5 weergaven met echte data van de 5 repo's.
- Oppakken, overdragen en onderwerp zetten werken vanuit UI en CLI (getest op een eigen MR van Casper).
- Korte README: installeren, starten, CLI-commando's.
- Screenshots van elke weergave voor Casper.

## Niet in scope

Eigen server of database, GitLab-labels, verspreiding/installatie voor het team, notificaties.

## UI-besluiten (Fable-review, 2026-12-01)

- Status is een badge met icoon, kleur en tekst; extra labels (auto-merge, rood/conflict bij draft) zijn kleinere badges ernaast. Merge train toont de positie.
- Reviewerkolom: per codeowner-groep één avatar (primaire reviewer) met vinkje bij approved, de rest als "+n", een lege stippellijn-cirkel zonder primaire reviewer.
- "Oppakken" staat in de rij; eigen MR's staan niet in Op te pakken.
- Per persoon: een knop "Kopieer" per persoon zet diens open MR's (zonder weggehaalde) als platte tekst op het klembord, gegroepeerd op status in de statusvolgorde, alleen statussen met MR's, regel `- <url> - <titel>`; daarna 2 s "Gekopieerd". Zelfde tekst via `GET /api/copy?person=<user>` en `mrdash copy --person <user>` (stdout).
- Per persoon: één persoon per volle breedte, approved en ingetrokken eerst, de rest en de geschiedenis (met MR-titels) ingeklapt.
- De tellers bovenaan zijn filterknoppen; het filter wordt bewaard in de instellingen.
- "Nog N approvals" is vervangen door "x van y regels akkoord" (approvalsLeft is een som over regels).
- Onderwerpbalk: effen groen alleen voor gemerged, gearceerd voor klaar om te mergen.
