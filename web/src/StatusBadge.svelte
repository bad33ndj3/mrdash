<script>
  import Icon from './Icon.svelte'
  import { tone } from './lib.js'
  // Only the short status word. What it waits for, and extra labels, sit once in the line below (MrRow).
  let { status, fixed = false } = $props()
</script>

{#if status.under}
  <!-- Draft: a grey third says Draft, the rest shows what the MR still waits for. -->
  <span class="badge split" class:fixed data-testid="status-badge" title={status.under.detail ? `Draft, ${status.under.label}: ${status.under.detail}` : `Draft, ${status.under.label}`}>
    <span class="head tone-idle">Draft</span>
    <span class="rest tone-{tone(status.under.key)}"><Icon name={status.under.key} /><span class="txt">{status.under.label}</span></span>
  </span>
{:else}
  <span class="badge tone-{tone(status.key)}" class:fixed data-testid="status-badge" title={status.detail ? `${status.label}: ${status.detail}` : status.label}><Icon name={status.key} /><span>{status.label}</span></span>
{/if}

<style>
  /* Text stays in ink for contrast in both themes; icon and border carry the tone. */
  .badge {
    display: inline-flex; align-items: center; gap: 6px; padding: 2px 8px; border-radius: 6px; white-space: nowrap;
    font-weight: 600; font-size: 14px; color: var(--ink); background: var(--w); border: 1px solid var(--c);
  }
  /* Same width in every row, so the eye can follow the column. */
  .fixed { width: 188px; }
  .badge :global(svg) { color: var(--c); flex: none; }
  .split { padding: 0; gap: 0; overflow: hidden; border-color: var(--idle); background: var(--sheet); }
  .head { flex: 0 0 56px; display: flex; align-items: center; justify-content: center; align-self: stretch; padding: 2px 4px; background: var(--rule); color: var(--ink); }
  .rest { flex: 1 1 0; min-width: 0; display: flex; align-items: center; gap: 4px; padding: 2px 6px; font-size: 13px; background: var(--w); }
  .txt { overflow: hidden; text-overflow: ellipsis; }
  .tone-go { --c: var(--go); --w: var(--go-wash); }
  .tone-stop { --c: var(--stop); --w: var(--stop-wash); }
  .tone-wait { --c: var(--wait); --w: var(--wait-wash); }
  .tone-rail { --c: var(--rail); --w: var(--rail-wash); }
  .tone-idle { --c: var(--idle); --w: var(--sheet); }
</style>
