<script>
  import { stops, stop, tone } from './lib.js'
  let { status } = $props()
  const at = $derived(stop(status.key))
</script>

<!-- One stop lit per MR: where it is on the way from draft to merged. -->
<span class="track tone-{tone(status.key)}" role="img" aria-label="Step {at + 1} of {stops.length}: {stops[at]}">
  {#each stops as name, i}
    <span class="stop" class:passed={i < at} class:here={i === at} title={name}></span>
  {/each}
</span>

<style>
  .track { display: inline-flex; align-items: center; gap: 0; position: relative; }
  .track::before {
    content: ''; position: absolute; left: 4px; right: 4px; top: 50%; height: 2px;
    background: var(--rule); transform: translateY(-50%);
  }
  .stop {
    position: relative; width: 9px; height: 9px; margin-right: 7px; border-radius: 50%;
    background: var(--sheet); border: 2px solid var(--rule);
  }
  .stop:last-child { margin-right: 0; }
  .passed { background: var(--rule); }
  .here { width: 13px; height: 13px; border: 0; background: var(--c); box-shadow: 0 0 0 3px var(--wash); }
  .tone-go { --c: var(--go); --wash: var(--go-wash); }
  .tone-stop { --c: var(--stop); --wash: var(--stop-wash); }
  .tone-wait { --c: var(--wait); --wash: var(--wait-wash); }
  .tone-rail { --c: var(--rail); --wash: var(--rail-wash); }
  .tone-idle { --c: var(--idle); --wash: var(--rule); }
</style>
