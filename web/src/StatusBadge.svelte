<script>
  import Icon from './Icon.svelte'
  import { tone } from './lib.js'
  // Only the short status word. What it waits for, and extra labels, sit once in the line below (MrRow).
  let { status, fixed = false } = $props()
</script>

<span class="badge tone-{tone(status.key)}" class:fixed data-testid="status-badge" title={status.detail ? `${status.label}: ${status.detail}` : status.label}><Icon name={status.key} /><span>{status.label}</span></span>

<style>
  /* Text stays in ink for contrast in both themes; icon and border carry the tone. */
  .badge {
    display: inline-flex; align-items: center; gap: 6px; padding: 2px 8px; border-radius: 6px; white-space: nowrap;
    font-weight: 600; font-size: 14px; color: var(--ink); background: var(--w); border: 1px solid var(--c);
  }
  /* Same width in every row, so the eye can follow the column. */
  .fixed { width: 188px; }
  .badge :global(svg) { color: var(--c); flex: none; }
  .tone-go { --c: var(--go); --w: var(--go-wash); }
  .tone-stop { --c: var(--stop); --w: var(--stop-wash); }
  .tone-wait { --c: var(--wait); --w: var(--wait-wash); }
  .tone-rail { --c: var(--rail); --w: var(--rail-wash); }
  .tone-idle { --c: var(--idle); --w: var(--sheet); }
</style>
