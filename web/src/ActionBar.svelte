<script>
  import { sel, clear } from './selection.svelte.js'
  import { safeUrl } from './lib.js'

  // Shown at the bottom once MRs are selected. Writes go through bulk() (one dry-run dialog for all);
  // copy and open only read. No bulk merge, on purpose.
  let { snap, bulk, notify, topics = [] } = $props()
  let topic = $state('')
  let copied = $state(false)
  const refs = $derived(sel.refs.filter((r) => snap.mrs[r]))

  async function copy() {
    try {
      const res = await fetch('/api/copy?' + refs.map((r) => 'mr=' + encodeURIComponent(r)).join('&'))
      if (!res.ok) throw new Error((await res.json()).error)
      await navigator.clipboard.writeText(await res.text())
      copied = true
      setTimeout(() => (copied = false), 2000)
    } catch (e) {
      notify('Copy failed: ' + e.message)
    }
  }
  function openAll() {
    let blocked = 0
    for (const r of refs) { const u = safeUrl(snap.mrs[r].url); if (u && !window.open(u, '_blank', 'noopener')) blocked++ }
    if (blocked) notify(`${blocked} tabs blocked by the browser: allow pop-ups for this page.`)
  }
</script>

{#if refs.length}
  <div class="abar" role="region" aria-label="Actions for the selection" data-testid="action-bar">
    <span class="count"><b>{refs.length}</b> selected</span>
    <button class="link" onclick={clear} data-testid="clear-selection">Clear selection</button>
    <span class="sep"></span>
    <button onclick={copy} data-testid="bulk-copy">{copied ? 'Copied' : 'Copy'}</button>
    <button onclick={openAll} data-testid="bulk-open">Open in GitLab</button>
    <span class="sep"></span>
    <form class="topic" onsubmit={(e) => { e.preventDefault(); bulk('topic', { topic }) }}>
      <input list="bulk-topics" placeholder="Topic" bind:value={topic} aria-label="Topic for the selection" data-testid="bulk-topic" />
      <datalist id="bulk-topics">{#each topics as t}<option value={t}></option>{/each}</datalist>
      <button type="submit" disabled={!topic.trim()}>Set</button>
    </form>
    <button onclick={() => bulk('claim')} data-testid="bulk-claim">Claim</button>
    <button onclick={() => bulk('automerge_on')} data-testid="bulk-automerge-on">Auto-merge on</button>
    <button onclick={() => bulk('automerge_off')} data-testid="bulk-automerge-off">Auto-merge off</button>
    <button onclick={() => bulk('retry')} data-testid="bulk-retry">Retry jobs</button>
    <button onclick={() => bulk('draft')} data-testid="bulk-draft">Mark as draft</button>
  </div>
{/if}

<style>
  .abar {
    position: fixed; z-index: 2; left: 50%; bottom: 16px; transform: translateX(-50%); width: min(1176px, calc(100vw - 32px));
    display: flex; align-items: center; gap: 8px; flex-wrap: wrap; padding: 10px 14px;
    background: var(--sheet); border: 1px solid var(--rail); border-radius: 10px; box-shadow: 0 6px 24px rgb(10 20 30 / .18);
    font-size: 14px;
  }
  .count b { font: 600 16px var(--display); }
  .link { border: 0; background: transparent; color: var(--rail); text-decoration: underline; padding: 4px 6px; }
  .sep { width: 1px; height: 22px; background: var(--rule); margin: 0 4px; }
  .topic { display: flex; gap: 6px; }
  .topic input { width: 150px; }
</style>
