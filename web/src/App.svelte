<script>
  import MrRow from './MrRow.svelte'
  import GroupedList from './GroupedList.svelte'
  import Who from './Who.svelte'
  import Icon from './Icon.svelte'
  import StatusBadge from './StatusBadge.svelte'
  import { whenRel, optimistic, busyLabel } from './rows.js'
  import { work, flash } from './work.svelte.js'
  import { actionLabel, change } from './threads.js'
  import { matches } from './filter.js'
  import { freshness } from './sync.js'
  import { api, ago, countLabel, statusOrder, actionOrder, tone, reviewLabel, cleanTitle, session, withNames, safeUrl } from './lib.js'
  import { groupMRs, toggled } from './group.js'
  import ActionBar from './ActionBar.svelte'
  import { sel, clear } from './selection.svelte.js'

  const tabs = [
    { id: 'mine', name: 'My MRs' },
    { id: 'review', name: 'To review' },
    { id: 'people', name: 'By person' },
    { id: 'topics', name: 'By topic' },
    { id: 'claimable', name: 'Up for grabs' },
    { id: 'audit', name: 'Audit log' },
    { id: 'settings', name: 'Settings' },
  ]
  const isTab = (id) => tabs.some((t) => t.id === id)
  let tab = $state(isTab(location.hash.slice(1)) ? location.hash.slice(1) : 'mine')
  // Saved by the Go server in ~/.config/mrdash/settings.json: same in every browser, kept after a restart.
  let settings = $state({ tab: '', groupBy: {}, collapsed: {}, filters: {}, repos: {} })
  let ready = false
  let timer
  function save() {
    if (!ready) return
    clearTimeout(timer)
    timer = setTimeout(() => api('/api/settings', JSON.parse(JSON.stringify(settings)), 'PUT').catch((e) => (toast = 'Settings not saved: ' + e.message)), 300)
  }
  api('/api/settings').then((s) => {
    settings = { repos: {}, ...s }
    if (!isTab(location.hash.slice(1)) && isTab(s.tab)) tab = s.tab
  }).catch(() => {}).finally(() => (ready = true))
  // What runs, and whether GitHub has a newer release. Best effort: no footer when it fails.
  let ver = $state(null)
  api('/api/version').then((v) => (ver = v)).catch(() => {})
  let snap = $state(null)
  let error = $state('')
  let loading = $state(false)
  let pending = $state(null) // the dry-run plan waiting for confirmation
  let toast = $state('')
  let copied = $state('')
  // Same text as `mrdash copy --person`: the server formats it, the button only puts it on the clipboard.
  async function copyPerson(user) {
    try {
      const res = await fetch('/api/copy?person=' + encodeURIComponent(user))
      if (!res.ok) throw new Error((await res.json()).error)
      await navigator.clipboard.writeText(await res.text())
      copied = user
      setTimeout(() => { if (copied === user) copied = '' }, 2000)
    } catch (e) {
      toast = 'Copy failed: ' + e.message
    }
  }

  // mode: '' the current snapshot (local, no GitLab call); 'poll' first waits for a check of every
  // open MR that starts after the click; 'refresh' first waits for a full load.
  async function load(mode = '') {
    if (mode) loading = mode
    try {
      const s = await api('/api/data' + (mode === 'refresh' ? '?refresh=1' : mode === 'poll' ? '?poll=1' : ''))
      session.me = s.me
      for (const r of Object.keys(work)) if (snap?.mrs[r]) s.mrs[r] = snap.mrs[r] // a write in flight keeps its row
      snap = s
      sync = s.sync
      error = ''
    } catch (e) {
      error = e.message
    }
    if (mode) loading = false
  }
  load()

  // Live: the server pushes every change of its sync status, and "data changed" with the refs
  // (SSE); the page then reads /api/data, which is local. The header shows only what the server
  // says (see sync.js). A hidden tab closes the stream, so the server stops asking GitLab; coming
  // back makes it check every open MR at once, and its first message says so.
  let live = $state(true) // false only after the stream failed: no "Offline" flash while it opens
  let sync = $state(null)
  let es
  function connect() {
    if (es || document.hidden) return
    live = true
    es = new EventSource('/api/events')
    es.onopen = () => { live = true }
    es.onerror = () => { live = false }
    es.onmessage = (e) => {
      live = true
      const ev = JSON.parse(e.data)
      sync = ev.sync
      if (!ev.data) return
      load().then(() => {
        for (const r of ev.changed || []) flash[r] = true
        setTimeout(() => { for (const r of ev.changed || []) delete flash[r] }, 2500)
      })
    }
  }
  function disconnect() {
    es?.close()
    es = null
  }
  connect()
  document.addEventListener('visibilitychange', () => (document.hidden ? disconnect() : connect()))
  let now = $state(Date.now())
  setInterval(() => (now = Date.now()), 1000)

  let audit = $state(null)
  let auditError = $state('')
  function loadAudit() {
    api('/api/audit').then((a) => { audit = a || []; auditError = '' }).catch((e) => (auditError = e.message))
  }
  $effect(() => { if (tab === 'audit') loadAudit() })

  // Effective config, read-only: edit config.toml and restart serve to change it.
  let config = $state(null)
  let configError = $state('')
  $effect(() => { if (tab === 'settings' && !config) api('/api/config').then((c) => (config = c)).catch((e) => (configError = e.message)) })
  const configRows = [
    ['projects', 'Projects', 'projects'],
    ['train_projects', 'Merge-train projects', 'trainProjects'],
    ['host', 'GitLab host', 'host'],
    ['merged_days', 'Merged MRs count for (days)', 'mergedDays'],
    ['rate_per_min', 'GitLab requests per minute', 'ratePerMin'],
    ['addr', 'Listens on', 'addr'],
  ]

  function go(id) {
    tab = id
    settings.tab = id
    save()
    history.replaceState(null, '', '#' + id)
  }

  // Every write is shown first as a dry run; GitLab only changes after "Apply".
  // The dialog opens at once and the dry run fills it; a second click while one is open does nothing.
  let seq = 0
  function act(body) {
    if (pending || work[body.ref]) return
    const id = ++seq
    pending = { id, body, plan: null }
    api('/api/action', { ...body, dryRun: true })
      .then((res) => { if (pending?.id === id) pending = { ...pending, plan: res.plan } })
      .catch((e) => { if (pending?.id === id) { pending = null; toast = e.message } })
  }
  // Bulk: one dry run for the whole selection; MRs where it cannot are skipped and named.
  function bulk(action, extra = {}) {
    if (pending) return
    const id = ++seq
    const body = { action, refs: sel.refs.filter((r) => snap.mrs[r]), ...extra }
    pending = { id, bulk: true, body, plans: null, skipped: [] }
    api('/api/bulk', { ...body, dryRun: true })
      .then((res) => { if (pending?.id === id) pending = { ...pending, plans: res.plans || [], skipped: res.skipped || [] } })
      .catch((e) => { if (pending?.id === id) { pending = null; toast = e.message } })
  }

  // One real write. The row shows the expected result and a busy line at once; the server's fresh
  // copy of that one MR replaces it, or the old row comes back when GitLab refuses.
  async function write(body, guard) {
    const ref = body.ref
    const before = snap.mrs[ref]
    work[ref] = busyLabel[body.action] || 'Working'
    if (before) snap.mrs[ref] = optimistic(before, body)
    try {
      const res = await api('/api/action', { ...body, guard: guard || '' })
      if (res.mr) snap.mrs[ref] = res.mr
      return res
    } catch (e) {
      if (before) snap.mrs[ref] = before
      throw e
    } finally {
      delete work[ref]
    }
  }
  // After writes: the server already re-read the touched MRs, so this only rebuilds the lists (no GitLab call).
  const relist = () => load()

  function confirm() {
    const p = pending
    if (!p || (p.bulk ? !p.plans?.length : !p.plan)) return
    pending = null
    if (p.bulk) return runBulk(p)
    write(p.body, p.plan.guard) // guard: what the dry run would send; the server re-reads GitLab and refuses if it changed
      .then((res) => { toast = `Applied: ${withNames(res.plan.summary, snap.users)}`; relist() })
      .catch((e) => {
        if (e.status === 409 && e.data?.plan) { // the MR moved on: show the new plan and ask again
          if (e.data.mr) snap.mrs[p.body.ref] = e.data.mr
          if (!pending) pending = { id: ++seq, body: p.body, plan: e.data.plan, changed: true }
          return
        }
        toast = `${p.body.ref}: ${e.message}`
      })
  }

  // Bulk runs per MR (three at a time), so every MR shows its own progress.
  let progress = $state(null)
  async function runBulk(p) {
    const { refs, ...rest } = p.body
    progress = { label: busyLabel[rest.action] || 'Working', items: p.plans.map((pl) => ({ ref: pl.ref, guard: pl.guard, state: 'wait', error: '' })) }
    const items = progress.items
    let next = 0
    const worker = async () => {
      while (next < items.length) {
        const it = items[next++]
        it.state = 'busy'
        try {
          await write({ ...rest, ref: it.ref }, it.guard)
          it.state = 'done'
        } catch (e) {
          it.state = 'fail'
          it.error = e.message
        }
      }
    }
    await Promise.all([worker(), worker(), worker()])
    const failed = items.filter((i) => i.state === 'fail')
    toast = `Applied to ${items.length - failed.length} MRs` + (failed.length ? `; failed: ${failed.map((f) => `${f.ref} (${f.error})`).join(', ')}` : '')
    if (!failed.length) {
      clear()
      const done = progress
      setTimeout(() => { if (progress === done) progress = null }, 3000)
    }
    relist()
  }

  const mrs = (refs) => refs.map((r) => snap.mrs[r]).filter(Boolean)
  const name = (u) => snap?.users[u]?.name || u
  const counts = $derived(snap ? { mine: snap.views.mine.length, review: snap.views.review.length, people: snap.views.people.length, topics: snap.views.topics.length, claimable: snap.views.claimable.length } : {})
  const topicNames = $derived(snap ? snap.views.topics.map((t) => t.name) : [])
  const newReviewers = $derived(pending?.plan?.variables?.users)

  // Per onderwerp: one search and one group-by for all topics; your own open MRs without a topic at the end.
  let topicSearch = $state('')
  const noTopic = $derived(snap ? mrs(snap.views.mine).filter((m) => !m.topic) : [])
  const topicList = $derived(snap ? snap.views.topics.filter((t) => !topicSearch || t.name.toLowerCase().includes(topicSearch.toLowerCase()) || mrs(t.mrs).some((m) => matches(m, topicSearch, name))) : [])
  const rawTopics = $derived(snap ? snap.views.topics : [])

  // Per persoon: people with news (approved, approval withdrawn) are open; the rest is one line each.
  const personBy = $derived(settings.groupBy.people ?? 'review')
  const peopleShut = $derived(settings.collapsed.people ?? [])
  function togglePerson(user, news) {
    settings.collapsed.people = toggled(peopleShut, 'person', user)
    save()
  }
  const personShut = (user, news) => (!news) !== peopleShut.includes('person:' + user)
</script>

<header>
  <nav aria-label="Views">
    <span class="mark" title={snap ? `${Object.values(snap.mrs).filter((m) => !m.mergedAt).length} open MRs in ${snap.projects.length} repos, viewed as ${name(snap.me)}` : ''}><img class="logo" src="/logo.png" alt="" width="22" height="22" /><span>Mr. Dash</span></span>
    {#each tabs as t}
      <button class:active={tab === t.id} aria-current={tab === t.id ? 'page' : undefined} onclick={() => go(t.id)}>
        {t.name}{#if snap && counts[t.id] !== undefined}<span class="n">{counts[t.id]}</span>{/if}
      </button>
    {/each}
    <span class="sync">
      {#if snap}
        {@const f = freshness(sync, { live, partial: snap.partial, clicked: loading === 'poll', now })}
        <span class="live" class:on={live && f.tone !== 'bad'} class:busy={f.tone === 'busy'} data-testid="live" aria-hidden="true"></span>
        <span class="fresh {f.tone}" data-testid="freshness" title={f.title}>{f.text}{#if f.extra}<span class="extra {f.extraTone}" data-testid="freshness-extra"> · {f.extra}</span>{/if}</span>
      {/if}
      <button onclick={() => load('poll')} disabled={loading === 'poll'} title="Compare every open MR with GitLab now (a few seconds)">{loading === 'poll' ? 'Checking…' : 'Refresh'}</button>
      <button class="link" onclick={() => load('refresh')} disabled={loading === 'refresh' || !!sync?.loading} title="Read everything again, also merged MRs and history (about a minute)" data-testid="full-refresh">{loading === 'refresh' || sync?.loading ? 'Reloading…' : 'Full refresh'}</button>
    </span>
  </nav>
</header>

<main>
  {#if error}
    <div class="notice">GitLab returned an error: {error}. Check `glab auth status` and click Refresh.</div>
  {/if}
  {#if ver?.update}
    <details class="notice update" data-testid="update">
      <summary><strong>Update available: v{ver.latest}</strong> (you run v{ver.current}) · <a href={ver.releaseUrl} target="_blank" rel="noreferrer">release notes</a> · how to update</summary>
      <ol>
        {#if ver.autoUpdate}<li>Nothing to do: <code>mrdash serve</code> installs it by itself within 6 hours and restarts.</li>{/if}
        <li>Sooner: run <code>go install github.com/bad33ndj3/mrdash@v{ver.latest}</code>, or download the archive from the <a href={ver.releaseUrl} target="_blank" rel="noreferrer">release page</a> and replace the <code>mrdash</code> binary.</li>
        <li>Restart <code>mrdash serve</code> (with <code>mrdash autostart on</code> it restarts itself).</li>
      </ol>
    </details>
  {/if}
  {#if snap?.warnings.length}
    <div class="notice">Not everything loaded: {snap.warnings.join('; ')}</div>
  {/if}

  {#if !snap && !error}
    <p class="empty">Loading MRs from GitLab…</p>
  {:else if snap}
    {#if tab === 'mine'}
      <GroupedList view="mine" mrs={mrs(snap.views.mine)} {snap} {act} topics={topicNames} {settings} {save} empty="You have no open MRs." />

    {:else if tab === 'review'}
      <GroupedList view="review" mrs={mrs(snap.views.review)} {snap} {act} topics={topicNames} focus="review" {settings} {save} empty="Nobody is waiting for your review." />

    {:else if tab === 'people'}
      <div class="toolbar">
        <span class="hint">Who reviews your open MRs. People with news are open.</span>
        <label>Group by
          <select value={personBy} onchange={(e) => { settings.groupBy.people = e.target.value; save() }} data-testid="groupby-people">
            <option value="review">Review state</option><option value="status">Status</option><option value="repo">Repo</option><option value="topic">Topic</option>
          </select>
        </label>
      </div>
      <div class="people">
        {#each snap.views.people as p (p.user)}
          {@const active = p.mrs.filter((x) => x.state !== 'REMOVED')}
          {@const first = active.filter((x) => x.approved || x.state === 'UNAPPROVED')}
          {@const rest = active.filter((x) => !first.includes(x))}
          {@const gone = p.mrs.filter((x) => x.state === 'REMOVED')}
          {@const news = first.length > 0}
          {@const shut = personShut(p.user, news)}
          <section class="person" class:shut data-testid="person" data-user={p.user}>
            <div class="phead">
              <button class="pbtn" onclick={() => togglePerson(p.user)} aria-expanded={!shut}>
                <svg class="chev" class:shut viewBox="0 0 16 16" aria-hidden="true"><path d="M4 6l4 4 4-4" /></svg>
                <Who user={p.user} users={snap.users} />
                <span class="pname">{name(p.user)}</span>
                <span class="sum">reviews <b>{active.length}</b>{#if active.filter((x) => x.approved).length}, <b class="ok">{active.filter((x) => x.approved).length}</b> approved{:else}, none approved yet{/if}{#if first.some((x) => !x.approved)}, <b class="warn">{first.filter((x) => !x.approved).length}</b> withdrawn{/if}</span>
              </button>
              <button class="copy" data-testid="copy-person" onclick={() => copyPerson(p.user)} disabled={!active.length}>{copied === p.user ? 'Copied' : 'Copy'}</button>
            </div>
            {#if !shut}
              {#snippet line(x)}
                {@const m = snap.mrs[x.ref]}
                <li class:gone={x.state === 'REMOVED'} data-testid="person-mr" data-ref={x.ref}>
                  <span class="rs" class:ok={x.approved} class:warn={x.state === 'UNAPPROVED' && !x.approved}>
                    {#if x.approved}<Icon name="ready" />approved{:else if x.state === 'UNAPPROVED'}<Icon name="conflict" />approval withdrawn{:else if x.state === 'REMOVED'}removed{:else}{reviewLabel[x.state] || x.state}{/if}
                  </span>
                  <a href={safeUrl(m.url)} target="_blank" rel="noreferrer">{cleanTitle(m.title)}</a>
                  <StatusBadge status={m.status} />
                  {#if x.state !== 'REMOVED' && !m.mergedAt}
                    <select class="hand" value="" aria-label="Hand over from {name(p.user)} on {m.ref}" data-testid="person-handover"
                      onchange={(e) => { const to = e.target.value; e.target.value = ''; if (to) act({ action: 'handover', ref: m.ref, from: p.user, to }) }}>
                      <option value="">Hand over…</option>
                      {#each Object.keys(snap.users).filter((u) => u !== m.author && !m.reviewers.some((r) => r.username === u)).sort() as u}<option value={u}>{name(u)}</option>{/each}
                    </select>
                    <button data-testid="person-remove" aria-label="Remove {name(p.user)} from {m.ref}" onclick={() => act({ action: 'remove', ref: m.ref, user: p.user })}>Remove</button>
                  {/if}
                </li>
              {/snippet}
              {#if personBy === 'review'}
                <ul class="pmrs">{#each first as x}{@render line(x)}{/each}</ul>
                {#if rest.length || gone.length}
                  <details class="rest" open={!news}>
                    <summary>{rest.length} not approved yet{gone.length ? `, ${gone.length} removed` : ''}</summary>
                    <ul class="pmrs">{#each [...rest, ...gone] as x}{@render line(x)}{/each}</ul>
                  </details>
                {/if}
              {:else}
                {#each groupMRs(active.map((x) => ({ ...snap.mrs[x.ref], x })), personBy, name) as g (g.key)}
                  <h5 class="pg" data-testid="person-group">{g.label} <span>{g.mrs.length}</span></h5>
                  <ul class="pmrs">{#each g.mrs as m (m.ref)}{@render line(m.x)}{/each}</ul>
                {/each}
              {/if}
              {#if p.events.length}
                {@const title = (ref) => cleanTitle(snap.mrs[ref]?.title || ref)}
                <details class="rest">
                  <summary>History ({p.events.length})</summary>
                  <ol class="events">
                    {#each p.events.slice(0, 10) as e}
                      <li><time>{whenRel(e.at)}</time><span>
                        {#if e.kind === 'approved'}approved “{title(e.ref)}”
                        {:else if e.kind === 'unapproved'}<em class="warn">withdrew approval</em> on “{title(e.ref)}”
                        {:else if e.removed?.includes(p.user)}removed from “{title(e.ref)}” by {name(e.actor)}
                        {:else}reviewer of “{title(e.ref)}”{e.auto ? '' : ` via ${name(e.actor)}`}{/if}
                      </span></li>
                    {/each}
                  </ol>
                </details>
              {/if}
            {/if}
          </section>
        {:else}<p class="empty">Your open MRs have no reviewers yet.</p>{/each}
      </div>

    {:else if tab === 'topics'}
      <div class="toolbar">
        <span class="hint">Merged MRs count up to {snap.mergedDays} days back.</span>
        <span class="tools">
          <input type="search" placeholder="Search topic or MR" bind:value={topicSearch} aria-label="Search" data-testid="topic-search" />
          <label>Group by
            <select value={settings.groupBy.topics ?? 'none'} onchange={(e) => { settings.groupBy.topics = e.target.value; save() }} data-testid="groupby-topics">
              <option value="none">None</option><option value="status">Status</option><option value="repo">Repo</option><option value="author">Author</option><option value="reviewer">Reviewer</option>
            </select>
          </label>
        </span>
      </div>
      {#each topicList as t (t.name)}
        {@const total = t.mrs.length}
        <section class="topic" data-testid="topic" data-topic={t.name}>
          <div class="thead">
            <h2>{t.name}</h2>
            <p>{actionOrder.filter((k) => t.counts[k]).map((k) => `${t.counts[k]} ${countLabel[k]}`).join(', ')}</p>
          </div>
          <div class="bar" role="img" aria-label="Split of {total} MRs by status">
            {#each statusOrder.filter((k) => t.counts[k]) as k}<span class="tone-{tone(k)} k-{k}" style="flex: {t.counts[k]}" title="{t.counts[k]} {countLabel[k]}"></span>{/each}
          </div>
          <GroupedList view="topics" scope="{t.name}/" bar={false} query={topicSearch && !t.name.toLowerCase().includes(topicSearch.toLowerCase()) ? topicSearch : ''} mrs={mrs(t.mrs)} {snap} {act} topics={topicNames} {settings} {save} />
        </section>
      {:else}
        {#if !rawTopics.length}<p class="empty">No topics yet. Open an MR and choose a topic, or use <code>mrdash topic set &lt;ref&gt; &lt;name&gt;</code>.</p>{:else}<p class="empty">No topic matches “{topicSearch}”.</p>{/if}
      {/each}
      {#if noTopic.length}
        {@const ntOpen = (settings.collapsed.topics ?? []).includes('none:(geen)')}
        <section class="topic notopic" data-testid="no-topic">
          <button class="thead nt" onclick={() => { settings.collapsed.topics = toggled(settings.collapsed.topics ?? [], 'none', '(geen)'); save() }} aria-expanded={ntOpen}>
            <svg class="chev" class:shut={!ntOpen} viewBox="0 0 16 16" aria-hidden="true"><path d="M4 6l4 4 4-4" /></svg>
            <h2>Without topic</h2><p>{noTopic.length} of your open MRs</p>
          </button>
          {#if ntOpen}<GroupedList view="topics" scope="(geen)/" bar={false} mrs={noTopic} {snap} {act} topics={topicNames} {settings} {save} />{/if}
        </section>
      {/if}

    {:else if tab === 'claimable'}
      <GroupedList view="claimable" mrs={mrs(snap.views.claimable)} {snap} {act} topics={topicNames} focus="claim" {settings} {save} defaultBy="repo" empty="Every group has a primary reviewer." />

    {:else if tab === 'audit'}
      {#if auditError}<div class="notice">Audit log not loaded: {auditError}</div>
      {:else if audit && !audit.length}<p class="empty">No writes yet. Every real write shows up here (kept locally in ~/.local/state/mrdash/audit.jsonl).</p>
      {:else if audit}
        <ol class="audit">
          {#each audit as e}
            <li data-testid="audit-row">
              <time>{whenRel(e.time)}</time>
              <span>{name(e.user)}</span>
              <span class="aref">{e.ref}</span>
              <strong>{actionLabel[e.action] || e.action}</strong>
              <span class="asum">{withNames(e.summary, snap.users)}</span>
              <span class="achange">{change(e, name)}</span>
            </li>
          {/each}
        </ol>
      {/if}
    {:else if tab === 'settings'}
      {#if configError}<div class="notice">Settings not loaded: {configError}</div>
      {:else if config}
        <dl class="config" data-testid="config">
          {#each configRows as [key, label, field]}
            {@const v = config[field]}
            <div data-key={key}>
              <dt>{label}</dt>
              <dd>
                {#if Array.isArray(v)}{#if v.length}<ul>{#each v as p}<li>{p}</li>{/each}</ul>{:else}<span class="none">none</span>{/if}
                {:else if field === 'ratePerMin' && v === 0}0 (no limit){:else}{v}{/if}
              </dd>
              <dd class="src" data-testid="config-source">{config.source[key] === 'file' ? 'config file' : config.source[key]}</dd>
            </div>
          {/each}
        </dl>
        <p class="hint">Read-only here. {#if config.fileExists}Edit <code>{config.file}</code> and restart <code>mrdash serve</code> to change these.{:else}No config file yet: run <code>mrdash init</code>, edit <code>{config.file}</code> and restart <code>mrdash serve</code>.{/if} <code>MRDASH_*</code> env vars override the file; flags override both.</p>
      {/if}
    {/if}
  {/if}
  {#if ver}
    <footer data-testid="about">
      <span>Mr. Dash {ver.current === 'dev' ? 'dev build' : 'v' + ver.current}</span>
      <a href={ver.repo} target="_blank" rel="noreferrer" data-testid="star">★ Star Mr. Dash on GitHub</a>
    </footer>
  {/if}
</main>

{#if pending}
  <div class="scrim" role="presentation" onclick={() => (pending = null)}></div>
  <div class="dialog" data-testid="dialog" role="dialog" aria-modal="true" aria-labelledby="dlg-t">
    <h2 id="dlg-t">{pending.body.action === 'topic' ? 'Save on this computer?' : 'Send to GitLab?'}</h2>
    {#if pending.bulk ? !pending.plans : !pending.plan}
      <div class="skel" data-testid="dialog-loading" aria-busy="true"><p>Planning {pending.bulk ? `${pending.body.refs.length} MRs` : pending.body.ref}…</p><span></span><span></span></div>
    {:else if pending.bulk}
      {#if pending.plans.length}
        <p>{pending.plans.length} {pending.plans.length === 1 ? 'MR' : 'MRs'}:</p>
        <ul class="bl" data-testid="bulk-plans">{#each pending.plans as p (p.ref)}<li><b>{p.ref}</b> {withNames(p.summary, snap.users)}</li>{/each}</ul>
        {#if pending.plans[0].notice}<p class="hint" data-testid="notice">{pending.plans[0].notice}</p>{/if}
      {:else}<p>None of the selected MRs can do this now.</p>{/if}
      {#if pending.skipped.length}
        <p class="hint">Skipped, because it cannot be done there:</p>
        <ul class="bl skip" data-testid="bulk-skipped">{#each pending.skipped as k (k.ref)}<li><b>{k.ref}</b> {k.reason}</li>{/each}</ul>
      {/if}
    {:else}
    {#if pending.changed}<p class="changed" data-testid="changed">The MR changed in GitLab since you looked. This is the new plan.</p>{/if}
    <p>{withNames(pending.plan.summary, snap.users)}.</p>
    {#if newReviewers}
      <p>Reviewers become: <b>{newReviewers.map(name).join(', ') || 'nobody'}</b></p>
    {:else if pending.plan.variables?.body}
      <pre>{pending.plan.variables.body}</pre>
    {/if}
    {#if pending.plan.notice}<p class="hint" data-testid="notice">{pending.plan.notice}</p>{/if}
    {/if}
    <div class="actions">
      <button onclick={() => (pending = null)}>Cancel</button>
      <button class="primary" data-testid="confirm" onclick={confirm} disabled={pending.bulk ? !pending.plans?.length : !pending.plan}>Apply</button>
    </div>
  </div>
{/if}

{#if snap}<ActionBar {snap} {bulk} notify={(m) => (toast = m)} topics={topicNames} />{/if}

{#if progress}
  <div class="progress" aria-live="polite" data-testid="bulk-progress">
    <p><b>{progress.label}</b> · {progress.items.filter((i) => i.state === 'done' || i.state === 'fail').length} of {progress.items.length}
      <button onclick={() => (progress = null)} aria-label="Close">×</button></p>
    <ul>{#each progress.items as it (it.ref)}<li data-state={it.state} data-ref={it.ref} title={it.error}><span class="dotst"></span>{it.ref}{#if it.error} <em>{it.error}</em>{/if}</li>{/each}</ul>
  </div>
{/if}

{#if toast}
  <div class="toast" role="status"><span>{toast}</span><button onclick={() => (toast = '')} aria-label="Close">×</button></div>
{/if}

<style>
  header { position: sticky; top: 0; z-index: 2; background: var(--ground); border-bottom: 1px solid var(--rule); }
  /* Never a scrolling nav: what does not fit wraps to the next line. */
  nav { display: flex; flex-wrap: wrap; align-items: center; gap: 0 2px; padding: 0 32px; max-width: 1240px; margin: 0 auto; }
  .mark { display: inline-flex; align-items: center; gap: 8px; font: 700 20px/1 var(--display); letter-spacing: -0.02em; margin-right: 18px; white-space: nowrap; }
  .logo { display: block; width: 22px; height: 22px; }
  nav > button { border: 0; border-radius: 0; background: transparent; padding: 16px 12px 13px; font: 500 16px/1.2 var(--display); color: var(--ink-soft); white-space: nowrap; border-bottom: 3px solid transparent; }
  nav > button:hover { color: var(--ink); }
  /* Active tab: ink text and a rule under it, never a filled block (that was the brightest thing in dark mode). */
  nav > button.active { color: var(--ink); border-bottom-color: var(--ink); }
  .n { margin-left: 6px; font: 500 13px var(--body); opacity: .7; }
  .busy { color: var(--rail); }
  .live { width: 8px; height: 8px; border-radius: 50%; background: var(--stop); flex: none; }
  .live.on { background: var(--go); }
  .live.on.busy { background: var(--rail); animation: beat 1.2s ease-in-out infinite; }
  @keyframes beat { 50% { opacity: .35; } }
  @media (prefers-reduced-motion: reduce) { .live.on.busy { animation: none; } }
  .fresh.late { color: var(--wait); }
  .fresh.bad, .extra.bad { color: var(--stop); }
  .sync .link { border: 0; background: transparent; color: var(--ink-soft); text-decoration: underline; padding: 4px 2px; }
  .sync { margin-left: auto; display: flex; gap: 10px; align-items: center; color: var(--ink-soft); font-size: 13px; white-space: nowrap; padding-left: 16px; }

  main { max-width: 1240px; margin: 0 auto; padding: 18px 32px 96px; }
  .toolbar { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; margin: 0 0 12px; font-size: 13px; color: var(--ink-soft); }
  .toolbar select, .toolbar input { margin-left: 6px; }
  .tools { display: flex; gap: 10px; align-items: center; }
  .empty { color: var(--ink-soft); padding: 24px 0; }
  .update { border-left-color: var(--rail); background: var(--rail-wash); }
  .update summary { cursor: pointer; }
  .update ol { margin: 8px 0 0; padding-left: 20px; }
  footer { margin-top: 40px; display: flex; gap: 16px; flex-wrap: wrap; color: var(--ink-soft); font-size: 13px; }
  .notice { margin-bottom: 16px; padding: 10px 14px; border-left: 4px solid var(--stop); background: var(--stop-wash); }
  .tone-go { --c: var(--go); } .tone-stop { --c: var(--stop); } .tone-wait { --c: var(--wait); } .tone-rail { --c: var(--rail); } .tone-idle { --c: var(--idle); }
  .chev { width: 18px; height: 18px; fill: none; stroke: var(--ink-soft); stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; transition: transform .15s; flex: none; }
  .chev.shut { transform: rotate(-90deg); }

  .people { display: grid; gap: 8px; }
  .person { background: var(--sheet); border: 1px solid var(--rule); border-radius: 10px; padding: 8px 20px 14px; }
  .person.shut { padding-bottom: 8px; }
  .phead { display: flex; gap: 12px; align-items: center; }
  .pbtn { all: unset; cursor: pointer; flex: 1; display: flex; align-items: center; gap: 10px; padding: 4px 0; min-width: 0; }
  .pbtn:focus-visible { outline: 2px solid var(--rail); outline-offset: 2px; border-radius: 4px; }
  .pname { font: 600 17px/1.2 var(--display); }
  .sum { color: var(--ink-soft); font-size: 13px; }
  .sum b { color: var(--ink); }
  .sum b.ok { color: var(--go); } .sum b.warn { color: var(--wait); }
  .pmrs { list-style: none; padding: 0; margin: 10px 0 0; display: grid; gap: 6px; }
  .pmrs li { display: grid; grid-template-columns: 170px minmax(0, 1fr) auto 130px; gap: 12px; align-items: center; font-size: 14px; }
  .pmrs a { text-decoration: none; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pmrs a:hover { text-decoration: underline; }
  .pmrs .gone { opacity: .5; }
  .hand { font-size: 13px; padding: 2px 6px; color: var(--ink-soft); }
  .pg { margin: 12px 0 0; font: 600 13px var(--body); color: var(--ink-soft); }
  .pg span { font-weight: 400; }
  .rs { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--ink-soft); }
  .rs.ok { color: var(--go); font-weight: 600; }
  .rs.warn, em.warn { color: var(--wait); font-weight: 600; font-style: normal; }
  .rest { margin-top: 10px; }
  .rest summary { cursor: pointer; color: var(--ink-soft); font-size: 13px; }
  .events { list-style: none; margin: 10px 0 0; padding: 10px 0 0; border-top: 1px dashed var(--rule); font-size: 13px; color: var(--ink-soft); display: grid; gap: 3px; }
  .events li { display: grid; grid-template-columns: 120px 1fr; gap: 8px; }

  .topic { margin-bottom: 28px; }
  .thead { display: flex; align-items: baseline; gap: 16px; flex-wrap: wrap; }
  .thead h2 { margin: 0; font: 600 22px/1.2 var(--display); }
  .thead p { margin: 0; color: var(--ink-soft); }
  .nt { all: unset; cursor: pointer; display: flex; align-items: center; gap: 10px; margin-bottom: 10px; }
  .nt h2 { color: var(--ink-soft); }
  .bar { display: flex; gap: 3px; height: 8px; margin: 8px 0 12px; }
  .bar span { background: var(--c); border-radius: 3px; }
  /* Solid green is for merged only; ready-to-merge is hatched so a topic never looks finished early. */
  .bar span.k-merged { background: var(--go); }
  .bar span.k-ready { background: repeating-linear-gradient(135deg, var(--go) 0 4px, var(--go-wash) 4px 8px); border: 1px solid var(--go); }

  .audit { list-style: none; margin: 0; padding: 0; border: 1px solid var(--rule); border-radius: 10px; background: var(--sheet); overflow: hidden; }
  .audit li { display: grid; grid-template-columns: 120px 140px 110px 130px minmax(0, 1fr) minmax(0, 1fr); gap: 12px; padding: 8px 16px; border-top: 1px solid var(--rule); font-size: 13px; align-items: baseline; }
  .audit li:first-child { border-top: 0; }
  .audit time, .asum { color: var(--ink-soft); }
  .achange { overflow-wrap: anywhere; }
  .config { margin: 0; border: 1px solid var(--rule); border-radius: 10px; background: var(--sheet); overflow: hidden; }
  .config > div { display: grid; grid-template-columns: 220px minmax(0, 1fr) 160px; gap: 12px; padding: 10px 16px; border-top: 1px solid var(--rule); font-size: 14px; align-items: baseline; }
  .config > div:first-child { border-top: 0; }
  .config dt { color: var(--ink-soft); }
  .config dd { margin: 0; overflow-wrap: anywhere; }
  .config ul { list-style: none; margin: 0; padding: 0; }
  .config .src, .config .none { color: var(--ink-soft); font-size: 13px; }
  .hint { color: var(--ink-soft); font-size: 13px; margin-top: 12px; }
  .scrim { position: fixed; inset: 0; z-index: 3; background: rgb(10 20 30 / .35); }
  .dialog { position: fixed; z-index: 4; left: 50%; top: 18vh; transform: translateX(-50%); width: min(520px, calc(100vw - 32px)); max-height: 70vh; overflow: auto; background: var(--sheet); border-radius: 12px; padding: 24px; border: 1px solid var(--rule); }
  .dialog h2 { margin: 0 0 10px; font: 600 22px var(--display); }
  .dialog p { margin: 6px 0; }
  .skel p { margin: 6px 0 12px; color: var(--ink-soft); }
  .skel span { display: block; height: 12px; margin: 8px 0; border-radius: 4px; background: linear-gradient(90deg, var(--rule), var(--ground), var(--rule)); background-size: 200% 100%; animation: shimmer 1.2s linear infinite; }
  .skel span + span { width: 60%; }
  @keyframes shimmer { to { background-position: -200% 0; } }
  @media (prefers-reduced-motion: reduce) { .skel span { animation: none; } }
  .progress { position: fixed; z-index: 3; right: 16px; bottom: 84px; width: 300px; max-height: 40vh; overflow: auto; background: var(--sheet); border: 1px solid var(--rule); border-radius: 10px; padding: 10px 14px; font-size: 14px; box-shadow: 0 6px 24px rgb(10 20 30 / .18); }
  .progress p { display: flex; gap: 6px; align-items: center; margin: 0 0 6px; }
  .progress p button { margin-left: auto; border: 0; background: transparent; padding: 0 4px; }
  .progress ul { list-style: none; margin: 0; padding: 0; }
  .progress li { display: flex; gap: 8px; align-items: center; padding: 2px 0; }
  .progress em { color: var(--stop); font-style: normal; }
  .dotst { width: 9px; height: 9px; border-radius: 50%; background: var(--rule); flex: none; }
  li[data-state=busy] .dotst { background: var(--rail); animation: pulse 1s ease-in-out infinite; }
  li[data-state=done] .dotst { background: var(--go); }
  li[data-state=fail] .dotst { background: var(--stop); }
  @keyframes pulse { 50% { opacity: .35; } }
  .dialog pre { background: var(--ground); padding: 10px; border-radius: 6px; white-space: pre-wrap; font-size: 13px; }
  .hint { color: var(--ink-soft); font-size: 13px; }
  .changed { background: var(--wait-wash); color: var(--ink); padding: 8px 10px; border-left: 3px solid var(--wait); }
  .bl { margin: 4px 0 8px; padding-left: 18px; font-size: 14px; display: grid; gap: 2px; }
  .bl.skip { color: var(--ink-soft); }
  .actions { display: flex; justify-content: end; gap: 8px; margin-top: 16px; }
  .toast { position: fixed; z-index: 5; bottom: 20px; left: 50%; transform: translateX(-50%); display: flex; gap: 12px; align-items: center; background: var(--ink); color: var(--sheet); padding: 10px 14px; border-radius: 8px; max-width: calc(100vw - 32px); }
  .toast button { background: transparent; color: inherit; border: 0; }

  @media (max-width: 1320px) {
    nav > button { padding-left: 9px; padding-right: 9px; }
  }
  @media (max-width: 760px) {
    nav { padding: 0 16px; }
    .mark { margin-right: 8px; }
    .mark span { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); } /* logo only; screen readers still read the name */
    nav > button { padding: 12px 7px 9px; font-size: 14px; }
    .sync { margin-left: 0; padding: 4px 0 8px; flex-basis: 100%; }
    main { padding: 14px 16px 64px; }
    .pmrs li { grid-template-columns: 1fr; gap: 2px; }
    .audit li { grid-template-columns: 1fr 1fr; }
    .config > div { grid-template-columns: 1fr; gap: 2px; }
  }
</style>
