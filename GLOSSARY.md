# Glossary: MR-review-dashboard

**Primaire reviewer**: de ene persoon per codeowner-groep die een MR echt bekijkt. Staat als reviewer in GitLab. GitLab zet eerst alle codeowners erop; de tool haalt die eraf en laat per groep snel een reviewer kiezen.
_Avoid_: reviewer (los), codeowner

**Codeowner-groep**: een groep mensen die samen eigenaar is van een stuk code (bv. contracting, platform). Per groep is één goedkeuring nodig.

**Overdragen**: de primaire reviewer van een MR wisselen naar iemand anders (bv. bij ziekte of vrij). Elke wissel blijft zichtbaar in de geschiedenis.
_Avoid_: herassignen

**Oppakken**: jezelf primaire reviewer maken van een MR.

**Onderwerp**: een groep MR's die bij elkaar horen (een epic, of iets als "pipeline-verbeteringen"). Het dashboard toont per onderwerp hoe ver de MR's zijn.
Een onderwerp is **lokaal per persoon**: het staat in `topics.json` op je eigen computer, niet in GitLab (geen comment, label of beschrijving). Een MR **aan een onderwerp hangen** kan door jou of AI, via de UI of `mrdash topic set`. Delen gaat met `mrdash topics export` en `import`.
_Avoid_: map, epic (een epic is maar één soort onderwerp), groep

**Waarheid**: GitLab. Het dashboard en AI lezen en schrijven reviewers, assignees en labels in GitLab; geen eigen opslag.

**Lokale tool**: iedereen in het team draait het dashboard op de eigen computer, met de eigen GitLab-login. Acties staan dus op eigen naam.
