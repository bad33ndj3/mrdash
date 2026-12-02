<script>
  import MrRow from './MrRow.svelte'
  import Icon from './Icon.svelte'
  import { statusCounts } from './rows.js'
  import { actionOrder, countLabel, tone } from './lib.js'
  import { groupOptions, groupMRs, toggled, isShut, splitDrafts } from './group.js'
  import { matches } from './filter.js'
  import { sel, pickAll } from './selection.svelte.js'

  // view: settings key; mrs: the already sorted MRs of this view.
  // bar=false hides the filter bar (Per onderwerp: one bar above all topics); scope keeps collapse keys of
  // several lists in one view apart (one per topic).
  let { view, mrs, snap, act, topics = [], focus = '', settings, save, defaultBy = 'none', empty = '', bar = true, scope = '', query = '' } = $props()
  const by = $derived(settings.groupBy[view] ?? defaultBy)
  const name = (u) => snap.users[u]?.name || u
  const counts = $derived(statusCounts(mrs))
  const filter = $derived(settings.filters?.[view] ?? '')
  const repo = $derived(settings.repos?.[view] ?? '')
  const repos = $derived([...new Set(mrs.map((m) => m.project))].sort())
  let search = $state('')
  const text = $derived(bar ? search : query)
  // A saved filter for a status or repo that no longer occurs would hide everything: ignore it then.
  const shown = $derived(mrs.filter((m) =>
    (!filter || !counts[filter] || m.status.key === filter) &&
    (!repo || !repos.includes(repo) || m.project === repo) &&
    matches(m, text, name)))
  const split = $derived(by === 'none' && filter !== 'draft' ? splitDrafts(shown) : { work: shown, drafts: [] })
  const groups = $derived(by === 'none'
    ? [{ key: '', label: '', mrs: split.work }, ...(split.drafts.length ? [{ key: 'draft', label: split.drafts.length === 1 ? 'Draft' : 'Drafts', mrs: split.drafts, fold: true }] : [])]
    : groupMRs(shown, by, name))
  const collapsed = $derived(settings.collapsed[view] ?? [])
  const key = (k) => scope + k

  function setFilter(k) {
    settings.filters ??= {}
    settings.filters[view] = filter === k ? '' : k
    save()
  }
  function setRepo(e) {
    settings.repos ??= {}
    settings.repos[view] = e.target.value
    save()
  }
  function setBy(e) {
    settings.groupBy[view] = e.target.value
    save()
  }
  function toggle(k) {
    settings.collapsed[view] = toggled(collapsed, by, key(k))
    save()
  }
  const tally = (list) => { const c = statusCounts(list); return actionOrder.filter((k) => c[k]).map((k) => [k, c[k]]) }
</script>

{#if bar}
  <div class="bar">
    <div class="filters" role="group" aria-label="Filter by status">
      {#each actionOrder.filter((k) => counts[k]) as k}
        <button class="fchip tone-{tone(k)}" aria-pressed={filter === k && !!counts[filter]} onclick={() => setFilter(k)} data-testid="filter" data-status={k}>
          <Icon name={k} /><b>{counts[k]}</b> {countLabel[k]}
        </button>
      {/each}
    </div>
    <div class="tools">
      <input type="search" placeholder="Search title, ref, person" bind:value={search} aria-label="Search" data-testid="search" />
      {#if repos.length > 1}
        <select value={repo} onchange={setRepo} aria-label="Repo" data-testid="repo-filter">
          <option value="">All repos</option>
          {#each repos as p}<option value={p}>{p.slice(p.lastIndexOf('/') + 1)}</option>{/each}
        </select>
      {/if}
      <label>Group by
        <select value={by} onchange={setBy} data-testid="groupby">
          {#each groupOptions as [id, label]}<option value={id}>{label}</option>{/each}
        </select>
      </label>
    </div>
  </div>
{/if}

{#if !shown.length}<p class="empty">{mrs.length ? 'Nothing matches this filter.' : empty}</p>{/if}
{#each groups as g (g.key + (g.fold ? ':fold' : ''))}
  {#if by === 'none' && !g.fold}
    {#if g.mrs.length}<div class="list">{#each g.mrs as mr (mr.ref)}<MrRow {mr} {snap} {act} {topics} {focus} list={g.mrs.map((m) => m.ref)} />{/each}</div>{/if}
  {:else}
    {@const shut = isShut(collapsed, view, by, key(g.key))}
    {@const refs = g.mrs.map((m) => m.ref)}
    {@const all = refs.every((r) => sel.refs.includes(r))}
    <section class="group" class:shut>
      <h3 class:selecting={sel.refs.length > 0}>
        <label class="gpick" title="Select everything in this group">
          <input type="checkbox" checked={all} indeterminate={!all && refs.some((r) => sel.refs.includes(r))} onclick={() => pickAll(refs)} data-testid="select-group" aria-label="Select all in {g.label}" />
        </label>
        <button data-testid="group-head" data-group={g.key} onclick={() => toggle(g.key)} aria-expanded={!shut}>
          <svg class="chev" class:shut viewBox="0 0 16 16" aria-hidden="true"><path d="M4 6l4 4 4-4" /></svg>
          <span class="gl">{g.label}</span><span class="gn">{g.mrs.length}</span>
          {#if by !== 'status'}
            <span class="gt" aria-label="Statuses in this group">
              {#each tally(g.mrs) as [k, n]}<span class="tone-{tone(k)}" title="{n} {countLabel[k]}"><Icon name={k} />{n}</span>{/each}
            </span>
          {/if}
        </button>
      </h3>
      {#if !shut}<div class="list">{#each g.mrs as mr (mr.ref)}<MrRow {mr} {snap} {act} {topics} {focus} list={refs} />{/each}</div>{/if}
    </section>
  {/if}
{/each}

<style>
  .bar { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; margin: 0 0 12px; font-size: 13px; color: var(--ink-soft); }
  .filters { display: flex; gap: 6px; flex-wrap: wrap; }
  .tools { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
  .tools input { width: 210px; }
  .fchip { display: inline-flex; align-items: center; gap: 6px; border-radius: 6px; padding: 2px 10px; color: var(--ink); background: var(--sheet); font-size: 13px; }
  .fchip :global(svg) { color: var(--c); }
  .fchip[aria-pressed='true'] { background: var(--rail-wash); border-color: var(--rail); box-shadow: inset 0 0 0 1px var(--rail); }
  .tone-go { --c: var(--go); } .tone-stop { --c: var(--stop); } .tone-wait { --c: var(--wait); } .tone-rail { --c: var(--rail); } .tone-idle { --c: var(--idle); }
  .bar select { margin-left: 6px; }
  .empty { color: var(--ink-soft); padding: 24px 0; }
  .list { border: 1px solid var(--rule); border-top: 0; border-bottom: 0; overflow: hidden; }
  div.list { border-top: 1px solid var(--rule); border-radius: 10px; border-bottom: 0; margin-bottom: 12px; }
  /* A group is one card: the header is a full row on the same sheet as the list. */
  .group { margin-bottom: 12px; border: 1px solid var(--rule); border-radius: 10px; overflow: hidden; background: var(--sheet); }
  .group .list { border: 0; border-top: 1px solid var(--rule); border-radius: 0; margin: 0; }
  h3 { margin: 0; display: flex; align-items: center; }
  .gpick { display: grid; place-items: center; padding-left: 12px; opacity: 0; transition: opacity .1s; }
  h3:hover .gpick, .gpick:focus-within, h3.selecting .gpick { opacity: 1; }
  .gpick input { width: 16px; height: 16px; margin: 0; accent-color: var(--rail); cursor: pointer; }
  h3 button { all: unset; box-sizing: border-box; flex: 1; cursor: pointer; display: flex; align-items: center; gap: 10px; padding: 10px 20px 10px 12px; font: 600 16px/1.3 var(--display); }
  h3 button:hover { background: color-mix(in srgb, var(--ground) 50%, var(--sheet)); }
  h3 button:focus-visible { outline: 2px solid var(--rail); outline-offset: -2px; }
  .chev { width: 18px; height: 18px; fill: none; stroke: var(--ink-soft); stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; transition: transform .15s; flex: none; }
  .chev.shut { transform: rotate(-90deg); }
  .gn { font: 500 14px var(--body); color: var(--ink-soft); }
  .gt { margin-left: auto; display: flex; gap: 14px; font: 500 13px var(--body); }
  .gt span { display: inline-flex; align-items: center; gap: 4px; color: var(--ink); }
  .gt :global(svg) { color: var(--c); }
</style>
