<script>
  import Who from './Who.svelte'
  import Icon from './Icon.svelte'
  import StatusBadge from './StatusBadge.svelte'
  import { ago, cleanTitle, copyRefs, groupLabel, pipelineLabel, safeUrl } from './lib.js'
  import { byAuthor } from './threads.js'
  import { reviewerSlots, rulesApproved, statusLine, extraLabel, whenRel, mrActions } from './rows.js'
  import { sel, pick as select } from './selection.svelte.js'
  import { work, flash } from './work.svelte.js'

  // list: the refs of the list this row is in, in visible order (for shift-click ranges).
  let { mr, snap, act, topics = [], focus = '', list = [] } = $props()
  const picked = $derived(sel.refs.includes(mr.ref))
  let open = $state(false)
  let pick = $state({})
  const picks = $derived(mr.groups.filter((g) => !g.approved && pick[g.name]).map((g) => [g.name, pick[g.name]]))
  let handTo = $state({})
  let topic = $state('')

  const me = $derived(snap.me)
  const mine = $derived(mr.author === me)
  const isMerged = $derived(!!mr.mergedAt)
  // "Iedereen" has no eligible list from GitLab: offer everyone mrdash has seen.
  const candidates = (g) => (g.type === 'ANYONE' ? Object.keys(snap.users).filter((u) => u !== mr.author).sort() : g.eligible)
  const name = (u) => snap.users[u]?.name || u
  const threadChips = $derived(byAuthor(mr.threads))
  const slotInfo = $derived(reviewerSlots(mr))
  const rules = $derived(rulesApproved(mr))
  // Groups I can pick up from the row itself (never my own MR).
  const pickable = $derived(mine || isMerged ? [] : mr.groups.filter((g) => g.needsPickup && g.type !== 'REGULAR' && (g.type === 'ANYONE' || g.eligible.includes(me))))
  const line = $derived(statusLine(mr, me, { name, groupLabel, focus }))
  const actions = $derived(mrActions(mr, me))
  const nThreads = $derived(mr.threads?.length || mr.openThreads || 0)

  // Per-row copy: one line, same text as the bulk copy. Brief tick, no toast.
  let copied = $state('') // '' | 'ok' | 'fail'
  async function copyRow(e) {
    e.stopPropagation()
    try { await copyRefs([mr.ref]); copied = 'ok' } catch { copied = 'fail' }
    setTimeout(() => (copied = ''), 1500)
  }

  // A click anywhere on the row opens it, except on its own controls.
  function rowClick(e) {
    if (e.target.closest('button, a, select, input, label, form, .panel')) return
    open = !open
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<article class="row" class:flash={!!flash[mr.ref]} class:busy={!!work[mr.ref]} class:open class:picked class:selecting={sel.refs.length > 0} class:ready={mr.status.key === 'ready'} data-testid="mr-row" data-ref={mr.ref} onclick={rowClick}>
  <div class="grid">
    <label class="pick" title="Select (shift-click: a range)">
      <input type="checkbox" checked={picked} data-testid="select-mr" aria-label="Select {mr.ref}"
        onclick={(e) => select(mr.ref, list, e.shiftKey)} />
    </label>
    <div class="main">
    <button class="head" onclick={() => (open = !open)} aria-expanded={open}>
      <span class="t">{cleanTitle(mr.title)}</span>
      <span class="meta">
        {#if !mine}<Who user={mr.author} users={snap.users} small />{/if}
        <span>{mr.ref}{mine ? '' : ` by ${name(mr.author)}`}</span>
        <span class="dot">{isMerged ? `merged ${ago(mr.mergedAt)} ago` : `${ago(mr.updatedAt)} ago`}</span>
        {#if mr.topic}<span class="dot topic">{mr.topic}</span>{/if}
        {#if nThreads}<span class="dot threads" data-testid="threads" title="Open threads: expand to see who and what"><Icon name="threads" />{nThreads} {nThreads === 1 ? 'thread' : 'threads'}</span>{/if}
      </span>
    </button>
    <button class="copyrow" class:done={copied} data-testid="copy-mr" aria-label="Copy {mr.ref}" title={copied === 'fail' ? 'Copy failed' : copied ? 'Copied' : 'Copy link, status and title'} onclick={copyRow}>
      <Icon name={copied === 'ok' ? 'check' : 'copy'} />
      <span class="sr" aria-live="polite">{copied === 'ok' ? 'Copied' : copied === 'fail' ? 'Copy failed' : ''}</span>
    </button>
    </div>
    <div class="status">
      <StatusBadge status={mr.status} fixed />
      {#if work[mr.ref]}<span class="working" data-testid="working" aria-live="polite"><span class="spin" aria-hidden="true"></span>{work[mr.ref]}…</span>{/if}
      {#if line || mr.status.labels?.length}
        <span class="line">
          {#each mr.status.labels ?? [] as l}<span class="tag" class:stop={!l.startsWith('Auto-merge')} title={l} data-testid="status-extra"><Icon name={l.startsWith('Auto-merge') ? 'automerge' : l === 'Conflict' ? 'conflict' : 'pipeline_failed'} />{extraLabel(l)}</span>{/each}
          {#if line}<span class="why" data-testid="status-line">{line}</span>{/if}
        </span>
      {/if}
    </div>
    <div class="people">
      {#if mr.groups.length}
        {#each slotInfo.slots as sl (sl.user || 'empty')}
          {#if sl.user}<Who user={sl.user} users={snap.users} approved={sl.approved} tip={sl.groups.map(groupLabel).join(', ')} />
          {:else if pickable.length}
            <button class="claim" data-testid="claim" title="Become primary reviewer for {pickable[0].name}" onclick={() => act({ action: 'claim', ref: mr.ref, group: pickable[0].name })}>
              <span aria-hidden="true">+</span> Claim{#if pickable.length > 1}<span class="cg">{groupLabel(pickable[0].name)}</span>{/if}
            </button>
          {:else}<span class="slot" title="No primary reviewer yet for {sl.groups.join(', ')}" aria-label="No primary reviewer for {sl.groups.join(', ')}"></span>{/if}
        {/each}
        {#if slotInfo.more}<span class="more" title="{slotInfo.more} other reviewers assigned">+{slotInfo.more}</span>{/if}
      {:else}
        {#each mr.reviewers as r (r.username)}
          <Who user={r.username} users={snap.users} state={r.state} approved={r.approved} />
        {/each}
      {/if}
    </div>
  </div>

  {#if open}
    <div class="panel">
      <div class="acts">
        <a class="gl" href={safeUrl(mr.url)} target="_blank" rel="noreferrer">Open in GitLab</a>
        {#each actions as a (a.action)}
          <button class:primary={a.primary} data-testid="mr-action" data-action={a.action} onclick={() => act({ action: a.action, ref: mr.ref })}>{a.label}</button>
        {/each}
      </div>
      <p class="facts">
        {#if mr.pipeline}<span>Pipeline {pipelineLabel[mr.pipeline] || mr.pipeline.toLowerCase()}</span>{/if}
        {#if rules.total}<span>{rules.done} of {rules.total} {rules.total === 1 ? 'rule' : 'rules'} approved</span>{/if}
        {#if mr.conflicts}<span>conflict with the target branch</span>{/if}
      </p>

      {#if mr.threads?.length}
        <section>
          <h4>Open threads
            <span class="chips" aria-label="Open threads per person">
              {#each threadChips as c (c.author)}
                <span class="chip" data-testid="thread-count" data-author={c.author} title="{name(c.author)}: {c.count} open {c.count === 1 ? 'thread' : 'threads'}"><Who user={c.author} users={snap.users} small /><b>{c.count}</b></span>
              {/each}
            </span>
          </h4>
          <ul class="threads">
            {#each mr.threads as t (t.id)}
              <li class="thread" data-testid="thread-item">
                <span class="gname"><Who user={t.author} users={snap.users} small /><strong>{name(t.author)}</strong></span>
                <span class="preview">{t.preview}</span>
                <a href={safeUrl(t.url)} target="_blank" rel="noreferrer">Open in GitLab</a>
              </li>
            {/each}
          </ul>
        </section>
      {/if}

      {#if !isMerged}
        {#if mr.groups.length}<section>
          <h4>Approval rules</h4>
          {#each mr.groups as g (g.name)}
            <div class="group" class:pickup={g.needsPickup}>
              <div class="gname">
                <strong title={g.name}>{groupLabel(g.name)}</strong>
                <span class="gstate">
                  {#if g.approved}approved by {g.approvedBy.map(name).join(', ') || 'someone'}
                  {:else if g.primary}primary reviewer {g.primary === me ? 'you' : name(g.primary)}
                  {:else if g.assigned.length}{g.assigned.length} reviewers, none chosen yet
                  {:else}no reviewer{/if}
                </span>
              </div>
              {#if !g.approved && !mine && g.type !== 'REGULAR' && (g.type === 'ANYONE' || g.eligible.includes(me)) && g.primary !== me}
                <button onclick={() => act({ action: 'claim', ref: mr.ref, group: g.name })}>Claim</button>
              {/if}
              {#if !g.approved && g.type !== 'REGULAR' && candidates(g).length}
                <span class="choose">
                  <select bind:value={pick[g.name]} aria-label="Choose reviewer for {g.name}">
                    <option value={undefined}>Choose reviewer</option>
                    {#each candidates(g) as u}<option value={u}>{name(u)}</option>{/each}
                  </select>
                  <button disabled={!pick[g.name]} onclick={() => act({ action: 'set', ref: mr.ref, group: g.name, user: pick[g.name] })}>Make sole reviewer</button>
                </span>
              {/if}
            </div>
          {/each}
          {#if picks.length > 1}
            <div class="group">
              <span class="gname"><strong>{picks.length} groups chosen</strong></span>
              <button class="primary" data-testid="set-all" onclick={() => act({ action: 'set_all', ref: mr.ref, picks: Object.fromEntries(picks) })}>Make sole reviewer for all {picks.length}</button>
            </div>
          {/if}
        </section>{/if}

        {#if mr.reviewers.length}
          <section>
            <h4>Reviewers</h4>
            {#each mr.reviewers as r (r.username)}
              <div class="group">
                <span class="gname"><Who user={r.username} users={snap.users} state={r.state} approved={r.approved} /><span>{name(r.username)}</span></span>
                <span class="choose">
                  <select bind:value={handTo[r.username]} aria-label="Hand over from {name(r.username)}">
                    <option value={undefined}>Hand over to…</option>
                    {#each Object.keys(snap.users).filter((u) => u !== mr.author && !mr.reviewers.some((x) => x.username === u)).sort() as u}<option value={u}>{name(u)}</option>{/each}
                  </select>
                  <button disabled={!handTo[r.username]} onclick={() => act({ action: 'handover', ref: mr.ref, from: r.username, to: handTo[r.username] })}>Hand over</button>
                  <button onclick={() => act({ action: 'remove', ref: mr.ref, user: r.username })}>Remove</button>
                </span>
              </div>
            {/each}
          </section>
        {/if}
      {/if}

      <section>
        <h4>Topic</h4>
        <form class="group" onsubmit={(e) => { e.preventDefault(); act({ action: 'topic', ref: mr.ref, topic }) }}>
          <input list="topics-{mr.ref}" placeholder={mr.topic || 'e.g. dark mode'} bind:value={topic} aria-label="Topic" />
          <datalist id="topics-{mr.ref}">{#each topics as t}<option value={t}></option>{/each}</datalist>
          <button type="submit" disabled={!topic.trim() && !mr.topic}>{topic.trim() ? 'Set topic' : 'Remove topic'}</button>
        </form>
      </section>

      {#if mr.history?.length}
        <section>
          <h4>History</h4>
          <ol class="history">
            {#each mr.history as e}
              <li><time>{whenRel(e.at)}</time>
                <span>{name(e.actor)}
                {#if e.kind === 'approved'}approved{:else if e.kind === 'unapproved'}withdrew approval{:else}
                  {#if e.added?.length}asked {e.added.map(name).join(', ')} to review{/if}{#if e.added?.length && e.removed?.length} and {/if}{#if e.removed?.length}removed {e.removed.map(name).join(', ')}{/if}
                  {#if e.auto}<em>(automatic, all codeowners)</em>{/if}
                {/if}</span>
              </li>
            {/each}
          </ol>
        </section>
      {/if}
    </div>
  {/if}
</article>

<style>
  .flash { animation: flash 2.4s ease-out; }
  @keyframes flash { from { background: var(--rail-wash); } to { background: transparent; } }
  @media (prefers-reduced-motion: reduce) { .flash { animation: none; outline: 1px solid var(--rail-wash); } }
  .working { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: var(--rail); }
  .spin { width: 11px; height: 11px; border-radius: 50%; border: 2px solid var(--rail-wash); border-top-color: var(--rail); animation: spin .8s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
  .busy button[data-testid=mr-action], .busy .claim { pointer-events: none; opacity: .5; }
  .row { background: var(--sheet); border-bottom: 1px solid var(--rule); cursor: pointer; }
  .row.open { cursor: default; }
  .row.ready { box-shadow: inset 4px 0 0 var(--go); background: color-mix(in srgb, var(--go-wash) 45%, var(--sheet)); }
  .grid { display: grid; grid-template-columns: 18px minmax(0, 1fr) 300px 170px; gap: 20px; align-items: center; padding: 10px 20px 10px 12px; }
  /* Quiet until needed: the checkbox shows on hover, on focus, or once anything is selected. */
  .pick { display: grid; place-items: center; opacity: 0; transition: opacity .1s; }
  .row:hover .pick, .pick:focus-within, .row.selecting .pick { opacity: 1; }
  .pick input { width: 16px; height: 16px; margin: 0; accent-color: var(--rail); cursor: pointer; }
  .row.picked { background: color-mix(in srgb, var(--rail-wash) 60%, var(--sheet)); }
  .main { display: flex; align-items: flex-start; gap: 4px; min-width: 0; }
  .main .head { flex: 0 1 auto; }
  .copyrow { flex: none; display: grid; place-items: center; width: 24px; height: 24px; padding: 0; border: 0; border-radius: 6px; background: transparent; color: var(--ink-soft); cursor: pointer; opacity: 0; transition: opacity .1s; }
  .row:hover .copyrow, .copyrow:focus-visible, .copyrow.done { opacity: 1; }
  .copyrow:hover { color: var(--rail); background: var(--rail-wash); }
  .copyrow:focus-visible { outline: 2px solid var(--rail); outline-offset: 1px; }
  .copyrow.done { color: var(--go); }
  @media (hover: none) { .copyrow { opacity: 1; } }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  .head { all: unset; box-sizing: border-box; cursor: pointer; display: grid; min-width: 0; gap: 2px; }
  .head:focus-visible { outline: 2px solid var(--rail); outline-offset: 4px; border-radius: 4px; }
  .row:hover .t { text-decoration: underline; text-decoration-color: var(--rule); text-underline-offset: 3px; }
  .t { font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .meta { display: flex; align-items: center; gap: 6px; min-width: 0; color: var(--ink-soft); font-size: 13px; white-space: nowrap; overflow: hidden; }
  .dot::before { content: '·'; margin-right: 6px; }
  .threads { display: inline-flex; align-items: center; gap: 4px; color: var(--ink); }
  .threads :global(svg) { color: var(--wait); }
  .status { display: grid; gap: 3px; justify-items: start; min-width: 0; }
  .line { display: flex; gap: 8px; align-items: center; font-size: 13px; color: var(--ink-soft); min-width: 0; max-width: 100%; }
  .why { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .tag { display: inline-flex; align-items: center; gap: 3px; color: var(--rail); font-weight: 500; white-space: nowrap; }
  .tag.stop { color: var(--stop); }
  .tag :global(svg) { width: 12px; height: 12px; }
  .people { display: flex; gap: 8px; justify-content: end; align-items: center; flex-wrap: wrap; }
  .slot, .more { display: inline-grid; place-items: center; min-width: 26px; height: 26px; border-radius: 13px; font: 600 12px var(--body); color: var(--ink-soft); }
  .slot { width: 26px; border: 1.5px dashed var(--rule); }
  /* The empty reviewer slot itself is the claim button: quiet, dashed, no extra row. */
  .claim { display: inline-flex; align-items: center; gap: 4px; height: 26px; padding: 0 10px 0 8px; border: 1.5px dashed var(--ink-soft); border-radius: 13px; background: transparent; font-size: 13px; font-weight: 600; color: var(--ink); white-space: nowrap; }
  .claim:hover { border-style: solid; border-color: var(--rail); color: var(--rail); }
  .claim span[aria-hidden] { font-size: 15px; line-height: 1; }
  .cg { font-weight: 400; color: var(--ink-soft); max-width: 90px; overflow: hidden; text-overflow: ellipsis; }

  .panel { padding: 4px 20px 20px; display: grid; gap: 14px; cursor: auto; }
  .acts { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
  .gl { color: var(--rail); font-weight: 600; margin-right: 8px; }
  .facts { display: flex; gap: 16px; flex-wrap: wrap; margin: 0; color: var(--ink-soft); font-size: 13px; }
  h4 { display: flex; align-items: center; gap: 12px; margin: 0 0 6px; font: 600 13px/1.3 var(--body); color: var(--ink-soft); }
  .chips { display: inline-flex; gap: 10px; }
  .chip { display: inline-flex; align-items: center; gap: 4px; color: var(--ink); }
  ul.threads { list-style: none; margin: 0; padding: 0; display: grid; }
  .thread { display: grid; grid-template-columns: 190px minmax(0, 1fr) auto; gap: 12px; align-items: center; padding: 6px 0; border-top: 1px dashed var(--rule); font-size: 13px; }
  .preview { color: var(--ink-soft); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .thread a { color: var(--rail); font-weight: 600; }
  .group { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; padding: 6px 0; border-top: 1px dashed var(--rule); }
  .group.pickup .gstate { color: var(--wait); font-weight: 600; }
  .gname { display: flex; align-items: center; gap: 8px; flex: 1 1 260px; }
  .gstate { color: var(--ink-soft); font-size: 13px; }
  .choose { display: flex; gap: 6px; }
  .history { list-style: none; margin: 0; padding: 0; display: grid; gap: 4px; font-size: 13px; }
  .history li { display: grid; grid-template-columns: 120px 1fr; gap: 8px; }
  .history time { color: var(--ink-soft); }
  .history em { color: var(--ink-soft); font-style: normal; }

  @media (max-width: 760px) {
    .grid { grid-template-columns: 18px 1fr auto; gap: 8px 12px; padding: 10px 16px 10px 8px; }
    .status { grid-column: 2; }
    .panel { padding: 4px 16px 16px; }
    .thread { grid-template-columns: 1fr auto; }
    .preview { grid-column: 1 / -1; grid-row: 2; }
  }
</style>
