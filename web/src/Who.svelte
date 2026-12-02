<script>
  import { reviewLabel, session } from './lib.js'
  let { user, users, state: review = '', approved = false, big = false, small = false, tip: groupTip = '' } = $props()
  const u = $derived(users[user] || { username: user })
  const initials = $derived((u.name || user).split(/[\s._-]+/).filter(Boolean).slice(0, 2).map((p) => p[0].toUpperCase()).join(''))
  const ok = $derived(approved || review === 'APPROVED')
  const changes = $derived(review === 'REQUESTED_CHANGES')
  // Ring classes are prefixed so they never style the tick (the old `.go` also framed the tick: bug).
  const ring = $derived(ok ? 'ring-go' : changes ? 'ring-stop' : review === 'REMOVED' ? 'ring-gone' : '')
  const isMe = $derived(!!session.me && user === session.me)
  let broken = $state(false) // avatar did not load without login: fall back to initials
  const tip = $derived(`${isMe ? 'You' : u.name || user}${groupTip ? ' (' + groupTip + ')' : ''}${ok ? ': approved' : review ? ': ' + (reviewLabel[review] || review) : ''}`)
</script>

<span class="who {ring}" class:me={isMe} class:big class:small title={tip} data-testid="avatar" data-initials={initials}>
  {#if u.avatar && !broken}<img src={u.avatar} alt="" referrerpolicy="no-referrer" onerror={() => (broken = true)} />{:else}{initials}{/if}
  {#if ok}<svg class="tick tick-go" data-testid="approved-tick" viewBox="0 0 12 12" aria-label="approved"><circle cx="6" cy="6" r="6" /><path d="M3.2 6.2l2 2 3.6-4" /></svg>
  {:else if changes}<svg class="tick tick-stop" viewBox="0 0 12 12" aria-label="asked for changes"><circle cx="6" cy="6" r="6" /><path d="M3.8 3.8l4.4 4.4M8.2 3.8l-4.4 4.4" /></svg>{/if}
</span>

<style>
  .who {
    position: relative; display: inline-grid; place-items: center; width: 26px; height: 26px; border-radius: 50%;
    background: var(--rail-wash); color: var(--rail); font: 600 11px/1 var(--body); flex: none;
    box-shadow: 0 0 0 2px var(--sheet), 0 0 0 3px var(--rule);
  }
  img { width: 100%; height: 100%; border-radius: 50%; object-fit: cover; }
  .small { width: 20px; height: 20px; font-size: 9px; }
  .big { width: 40px; height: 40px; font-size: 15px; }
  /* Your own photo: a solid rail ring, so you find yourself at a glance. */
  .me { box-shadow: 0 0 0 2px var(--sheet), 0 0 0 4px var(--rail); }
  .ring-go { box-shadow: 0 0 0 2px var(--sheet), 0 0 0 4px var(--go); }
  .ring-stop { box-shadow: 0 0 0 2px var(--sheet), 0 0 0 4px var(--stop); }
  .ring-gone { opacity: .45; }
  .tick { position: absolute; right: -5px; bottom: -5px; width: 13px; height: 13px; }
  .big .tick { width: 17px; height: 17px; }
  .tick circle { stroke: var(--sheet); stroke-width: 1.5; }
  .tick-go circle { fill: var(--go); }
  .tick-stop circle { fill: var(--stop); }
  .tick path { fill: none; stroke: #fff; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
</style>
