<script>
  import { tick } from 'svelte'
  import { activeRepos, repoLabel, toggleRepo, shortRepo } from './filter.js'

  // all: repos in this view; selected: saved list (empty = all); onchange(list) gets the new list.
  let { all, selected = [], onchange } = $props()
  const active = $derived(activeRepos(selected, all))
  const ticked = (p) => !active.length || active.includes(p)
  let open = $state(false)
  let root

  // Shift- or alt-click on a repo is the quick "only this one".
  async function pick(e, p) {
    const box = e.currentTarget
    onchange(e.shiftKey || e.altKey ? [p] : toggleRepo(active, all, p))
    await tick()
    box.checked = ticked(p) // the browser already flipped it: show what the list says
  }
  function away(e) { if (open && !root.contains(e.target)) open = false }
  function keys(e) { if (e.key === 'Escape' && open) { open = false; root.querySelector('button').focus() } }
</script>

<svelte:window onclick={away} onkeydown={keys} />

<div class="repos" bind:this={root}>
  <button class="trigger" class:on={active.length > 0} aria-haspopup="true" aria-expanded={open} onclick={() => (open = !open)} data-testid="repo-filter">
    {repoLabel(active)}
    <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4 6l4 4 4-4" /></svg>
  </button>
  {#if open}
    <div class="pop" role="group" aria-label="Repos" data-testid="repo-menu">
      <button class="all" disabled={!active.length} onclick={() => onchange([])} data-testid="repo-all">All repos</button>
      {#each all as p}
        <div class="opt">
          <label>
            <input type="checkbox" checked={ticked(p)} onclick={(e) => pick(e, p)} data-testid="repo-option" data-repo={p} />
            {shortRepo(p)}
          </label>
          <button class="only" onclick={() => onchange([p])} aria-label="Only {shortRepo(p)}" data-testid="repo-only" data-repo={p}>only</button>
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .repos { position: relative; }
  .trigger { display: inline-flex; align-items: center; gap: 6px; background: var(--sheet); padding: 4px 8px 4px 12px; }
  .trigger.on { border-color: var(--rail); background: var(--rail-wash); }
  .trigger svg { width: 14px; height: 14px; fill: none; stroke: var(--ink-soft); stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
  .pop { position: absolute; right: 0; top: calc(100% + 4px); z-index: 20; min-width: 200px; padding: 6px; background: var(--sheet); border: 1px solid var(--rule); border-radius: 10px; box-shadow: 0 6px 20px rgba(24, 36, 47, .14); }
  .all { all: unset; box-sizing: border-box; width: 100%; padding: 4px 8px; font-size: 12px; color: var(--rail); cursor: pointer; border-radius: 6px; }
  .all:disabled { color: var(--ink-soft); cursor: default; }
  .all:not(:disabled):hover { background: var(--rail-wash); }
  .all:focus-visible { outline: 2px solid var(--rail); }
  .opt { display: flex; align-items: center; border-radius: 6px; }
  .opt:hover { background: color-mix(in srgb, var(--ground) 50%, var(--sheet)); }
  .opt label { flex: 1; display: flex; align-items: center; gap: 8px; padding: 5px 8px; cursor: pointer; }
  .opt input { width: 16px; height: 16px; margin: 0; padding: 0; accent-color: var(--rail); }
  .only { border: 0; background: none; padding: 2px 8px; margin-right: 4px; font-size: 12px; color: var(--rail); opacity: 0; }
  .opt:hover .only, .only:focus-visible { opacity: 1; }
</style>
