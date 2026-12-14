<script>
  import { onMount } from 'svelte'
  import { api, errText, ago, stamp } from './api.js'
  import Avatar from './Avatar.svelte'
  import Assets from './Assets.svelte'
  import GameSettings from './GameSettings.svelte'
  import GameHeader from './GameHeader.svelte'

  let { refreshing = false, onBack } = $props()

  // who is on a task, for showing: several accounts can share a name
  const names = (t) => (t.assigned ?? []).map((p) => p.name || p.login).join(', ')

  let status = $state(null)
  let tasks = $state([])
  let history = $state([])
  let sync = $state(null)
  let checking = $state(false)
  let now = $state(Date.now())

  let view = $state('tasks') // tasks | assets
  let selectedId = $state('')
  let message = $state('')
  let busy = $state('') // play | build | update | submit | ''

  // submitting: a pop-up over whichever view is open (tasks or art)
  let submitInfo = $state(null)
  let submitting = $state(false)
  let subTitle = $state('')
  let subBody = $state('')
  let subError = $state('')
  let subDone = $state('') // the server's reply once sent; the pop-up then just says so

  let settingsOpen = $state(false)

  let adding = $state(false)
  let newKind = $state('bug') // bug | feature
  let newTitle = $state('')
  let newDetails = $state('')
  let detailsBox = $state(null)
  let comment = $state('')

  // sidebar: tab, search and filters (folded away until asked for)
  let tab = $state('active') // active | completed
  let query = $state('')
  let kind = $state('') // '' = all kinds, else a lowercased title prefix such as "bug"
  let who = $state('') // '' | mine | free
  let filtersOpen = $state(false)
  let searchBox = $state(null)

  const isDone = (t) => /done|complete|closed|✓/i.test(t.status || '') // keep in step with tasks.Done
  // kindOf reads the "Bug:" / "Feature:" style prefix of a title.
  const kindOf = (t) => {
    const m = /^\s*([a-z][\w ]{0,15}?)\s*:/i.exec(t.title || '')
    return m ? m[1].toLowerCase() : 'other'
  }
  const label = (k) => (k === 'other' ? 'Other' : k[0].toUpperCase() + k.slice(1))
  // a title without its "Bug:" prefix: the kind shows on the line under it
  const bare = (t) => (kindOf(t) === 'other' ? t.title : t.title.replace(/^[^:]*:\s*/, ''))
  // the line under a task's title
  const meta = (t) => {
    const k = kindOf(t) === 'other' ? '' : label(kindOf(t)) + ' · '
    const on = t.assigned?.length > 0
    if (isDone(t)) return k + (on ? `Done by ${names(t)}` : 'Done')
    return k + (on ? names(t) : 'Nobody yet')
  }

  const active = $derived(tasks.filter((t) => !isDone(t)))
  const completed = $derived(tasks.filter(isDone))
  const inTab = $derived(tab === 'active' ? active : completed)
  // kinds present on the board, most common first, "other" last
  const kinds = $derived.by(() => {
    const n = {}
    for (const t of tasks) n[kindOf(t)] = (n[kindOf(t)] || 0) + 1
    return Object.keys(n).sort((a, b) => (a === 'other') - (b === 'other') || n[b] - n[a])
  })
  const shown = $derived.by(() => {
    const q = query.trim().toLowerCase()
    const me = (status?.boardMe || status?.me || '').toLowerCase()
    return inTab.filter((t) => {
      if (kind && kindOf(t) !== kind) return false
      if (who === 'mine' && !isMine(t, me)) return false
      if (who === 'free' && t.assigned?.length) return false
      if (!q) return true
      const text = [t.title, t.notes, ...(t.assigned ?? []).map((p) => `${p.login} ${p.name}`), ...(t.comments ?? []).map((c) => `${c.by} ${c.name ?? ''} ${c.text}`)]
      return text.join('\n').toLowerCase().includes(q)
    })
  })
  const filterCount = $derived((kind ? 1 : 0) + (who ? 1 : 0))
  const filtering = $derived(!!(query.trim() || kind || who))
  const clearFilters = () => ((query = ''), (kind = ''), (who = ''))

  const selected = $derived(tasks.find((t) => t.id === selectedId))
  const isMine = (t, me) => (t.assigned ?? []).some((p) => p.login.toLowerCase() === me)
  const meOnSelected = $derived(!!selected && isMine(selected, (status?.boardMe || status?.me || '').toLowerCase()))

  async function assign(on) {
    if (!selected || busy === 'assign') return
    const id = selected.id
    busy = 'assign'
    message = ''
    try {
      await api().Assign(id, on)
      await load()
    } catch (e) {
      message = errText(e)
    } finally {
      busy = ''
    }
  }
  // BUILD only works on tasks that are still open
  const buildTask = $derived(selected && !isDone(selected) ? selected : null)

  function startAdding() {
    tab = 'active'
    adding = true
  }

  onMount(() => {
    load()
    check()
    const tick = setInterval(() => (now = Date.now()), 1000)
    const poll = setInterval(check, 60_000)
    // the assistant commits from its own window: keep SUBMIT's state current
    // (local git only, so cheap), and at once when you come back to this one
    const refreshSubmit = async () => {
      try {
        submitInfo = await api().SubmitState()
      } catch {}
    }
    const submitPoll = setInterval(refreshSubmit, 5_000)
    window.addEventListener('focus', refreshSubmit)
    const onKey = (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
        e.preventDefault()
        searchBox?.focus()
      } else if (e.key === 'Escape' && submitting) {
        if (busy !== 'submit') closeSubmit()
      } else if (e.key === 'Escape' && !/INPUT|TEXTAREA|SELECT/.test(e.target?.tagName)) {
        selectedId = ''
      }
    }
    window.addEventListener('keydown', onKey)
    return () => {
      clearInterval(tick)
      clearInterval(poll)
      clearInterval(submitPoll)
      window.removeEventListener('focus', refreshSubmit)
      window.removeEventListener('keydown', onKey)
    }
  })

  async function load() {
    const a = api()
    ;[status, tasks, history, submitInfo] = await Promise.all([a.Status(), a.Tasks(), a.History(), a.SubmitState()])
  }

  async function openSubmit() {
    message = ''
    submitInfo = await api().SubmitState()
    subError = ''
    subDone = ''
    if (!submitInfo.can) {
      // shown in the pop-up so it is seen from the art view too
      subError = submitInfo.reason
      subTitle = ''
      subBody = ''
    } else {
      subTitle = submitInfo.title
      subBody = submitInfo.body ?? ''
    }
    submitting = true
  }

  function closeSubmit() {
    submitting = false
    subError = ''
    subDone = ''
  }

  async function sendSubmit() {
    if (busy === 'submit') return
    busy = 'submit'
    subError = ''
    try {
      subDone = (await api().Submit(subTitle, subBody)) || 'Sent'
      await Promise.all([check(), load()])
    } catch (e) {
      subError = errText(e) // keep the pop-up open with what was typed
    } finally {
      busy = ''
    }
  }

  async function check() {
    if (checking) return
    checking = true
    try {
      sync = await api().CheckSync()
    } finally {
      checking = false
    }
  }

  async function act(kind, fn) {
    busy = kind
    message = ''
    try {
      message = (await fn()) || ''
      await load()
    } catch (e) {
      message = errText(e)
    } finally {
      busy = ''
    }
  }

  const play = () => act('play', () => api().Play())
  const build = () => act('build', () => api().Build(buildTask?.id ?? ''))
  const update = () =>
    act('update', async () => {
      const m = await api().Update()
      await check()
      return m
    })

  const canAdd = $derived(newTitle.trim() !== '' && newDetails.trim() !== '')

  async function addTask() {
    if (!canAdd || busy === 'add') return
    busy = 'add'
    message = ''
    try {
      await api().AddTask(newKind, newTitle, newDetails)
      newTitle = ''
      newDetails = ''
      adding = false
      await load()
    } catch (e) {
      message = errText(e) // keep what was typed
    } finally {
      busy = ''
    }
  }

  async function sendComment() {
    const text = comment.trim()
    if (!text || !selected) return
    await act('', () => api().Comment(selected.id, text))
    comment = ''
  }

  function pick(t) {
    selectedId = selectedId === t.id ? '' : t.id
    message = ''
  }

  const lines = (s) => (s || '').split('\n').filter((l) => l.trim())
</script>

<div class="screen">
  <GameHeader
    active={checking || refreshing || busy === 'update' || busy === 'submit'}
    status={sync?.state === 'current' && !sync.mainBehind ? `Up to date · checked ${ago(sync.checked, now)}` : ''}
    onLogoClick={onBack}
  >
    <button class="game" onclick={onBack} title="All games">
      <span>{status?.game ?? ''}</span>
      <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 9l6 6 6-6" fill="none" stroke="currentColor" stroke-width="2" /></svg>
    </button>
    <button class="gear" onclick={() => (settingsOpen = true)} title="Game settings" aria-label="Game settings">
      <svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <circle cx="12" cy="12" r="3" />
        <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
      </svg>
    </button>

    <div class="views" role="tablist" aria-label="View">
      <button role="tab" aria-selected={view === 'tasks'} class:on={view === 'tasks'} onclick={() => (view = 'tasks')}>Tasks</button>
      <button role="tab" aria-selected={view === 'assets'} class:on={view === 'assets'} onclick={() => (view = 'assets')}>Assets</button>
    </div>

    <span class="sync" title={status?.dir ?? ''}>
      {#if sync?.state === 'behind'}
        <span class="dot new"></span>
        {sync.behind} new update{sync.behind === 1 ? '' : 's'}
        <button class="btn small" onclick={update} disabled={busy === 'update'}>{busy === 'update' ? 'Getting...' : 'Get'}</button>
      {:else if sync?.state === 'offline'}
        <span class="dot off"></span><span title="Can't reach the server · checked {ago(sync.checked, now)}">Offline</span>
      {:else if sync?.state === 'local'}
        Not on the studio server
      {/if}
      {#if sync?.mainBehind}
        <span class="dot new"></span>
        <span title="You're working on the branch {sync.branch}. Ask your assistant to bring main's changes into it.">
          {sync.mainBehind} new update{sync.mainBehind === 1 ? '' : 's'} on main
        </span>
      {/if}
      {#if sync?.dirty}<span class="unsaved">Unsaved work</span>{/if}
    </span>

    <div class="actions">
      <button class="btn primary" onclick={build} disabled={busy === 'build'} title={buildTask ? `Build: ${buildTask.title}` : 'Open your assistant'}>
        <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 20h16M7 16l9-9 3 3-9 9H7z" fill="none" stroke="currentColor" stroke-width="2" /></svg>
        {busy === 'build' ? 'Opening...' : 'Build'}
      </button>
      <button class="btn" onclick={play} disabled={busy === 'play'} title={status?.engineMissing ? 'Downloads the game engine first' : ''}>
        <svg width="12" height="12" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 4l14 8-14 8z" fill="currentColor" /></svg>
        {busy === 'play' ? 'Starting...' : 'Play'}
      </button>
      <!-- greyed out with nothing to send; the wrapper shows why on hover,
           since a disabled button gets no mouse events -->
      <span class="submit-wrap" title={submitInfo?.can ? 'Your change is ready to send' : (submitInfo?.reason ?? '')}>
      <button class="btn" class:submit-ready={submitInfo?.can} onclick={openSubmit} disabled={busy === 'submit' || !submitInfo?.can}>
        <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 12l16-8-6 16-3-6z" fill="none" stroke="currentColor" stroke-width="2" /></svg>
        {busy === 'submit' ? 'Sending...' : 'Submit'}
        {#if submitInfo?.can}<span class="dot new" aria-label="ready"></span>{/if}
      </button>
      </span>
    </div>
  </GameHeader>

  {#if view === 'assets'}
    <Assets />
  {:else}
  <div class="layout">
    <aside>
      <div class="tools">
        <div class="tabbar">
          <div class="tabs" role="tablist">
            <button role="tab" aria-selected={tab === 'active'} class:on={tab === 'active'} onclick={() => (tab = 'active')}>
              To do · {active.length}
            </button>
            <button role="tab" aria-selected={tab === 'completed'} class:on={tab === 'completed'} onclick={() => ((tab = 'completed'), (adding = false))}>
              Done · {completed.length}
            </button>
          </div>
          <button class="add" onclick={startAdding} title="New task" aria-label="New task">
            <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4v16M4 12h16" stroke="currentColor" stroke-width="2" /></svg>
          </button>
        </div>

        <div class="searchbar">
          <input
            type="search"
            bind:this={searchBox}
            bind:value={query}
            placeholder="Search"
            aria-label="Search tasks"
            onkeydown={(e) => e.key === 'Escape' && (query = '')}
          />
          <button class="filter" class:on={filtersOpen || filterCount} aria-expanded={filtersOpen} onclick={() => (filtersOpen = !filtersOpen)}>
            Filter{filterCount ? ` · ${filterCount}` : ''}
          </button>
        </div>

        {#if filtersOpen}
          <div class="filters">
            <div class="chips">
              <button class="chip" class:on={kind === ''} onclick={() => (kind = '')}>All</button>
              {#each kinds as k (k)}
                <button class="chip" class:on={kind === k} onclick={() => (kind = kind === k ? '' : k)}>{label(k)}</button>
              {/each}
            </div>
            <div class="chips">
              <button class="chip" class:on={who === ''} onclick={() => (who = '')}>Anyone</button>
              <button class="chip" class:on={who === 'mine'} onclick={() => (who = 'mine')}>Mine</button>
              <button class="chip" class:on={who === 'free'} onclick={() => (who = 'free')}>Nobody yet</button>
            </div>
          </div>
        {/if}
      </div>

      <div class="cards">
        {#if adding}
          <div class="adding">
            <div class="row" role="radiogroup" aria-label="Kind">
              <button class="chip" role="radio" aria-checked={newKind === 'bug'} class:on={newKind === 'bug'} onclick={() => (newKind = 'bug')}>Bug</button>
              <button class="chip" role="radio" aria-checked={newKind === 'feature'} class:on={newKind === 'feature'} onclick={() => (newKind = 'feature')}>Feature</button>
            </div>
            <input
              bind:value={newTitle}
              placeholder={newKind === 'bug' ? 'Short title, e.g. "Ball sticks to the paddle"' : 'Short title, e.g. "Double jump"'}
              aria-label="Title"
              {@attach (el) => el.focus()}
              onkeydown={(e) => (e.key === 'Enter' ? detailsBox?.focus() : e.key === 'Escape' && (adding = false))}
            />
            <textarea
              rows="4"
              bind:this={detailsBox}
              bind:value={newDetails}
              placeholder={newKind === 'bug'
                ? 'What happens, how to make it happen, and what should happen instead'
                : 'What it should do, and why'}
              aria-label="Description"
              onkeydown={(e) => ((e.ctrlKey || e.metaKey) && e.key === 'Enter' ? addTask() : e.key === 'Escape' && (adding = false))}
            ></textarea>
            <div class="row">
              <button class="btn primary small" onclick={addTask} disabled={!canAdd || busy === 'add'}>{busy === 'add' ? 'Adding...' : 'Add'}</button>
              <button class="btn small" onclick={() => (adding = false)}>Cancel</button>
            </div>
          </div>
        {/if}

        {#each shown as t (t.id)}
          <button class="card" class:picked={t.id === selectedId} class:done={isDone(t)} onclick={() => pick(t)}>
            <span class="title">{bare(t)}</span>
            <span class="meta">{meta(t)}</span>
          </button>
        {:else}
          {#if filtering}
            <p class="empty">No matches · <button class="inline-link" onclick={clearFilters}>Clear</button></p>
          {:else if !adding}
            <p class="empty">{tab === 'active' ? 'No tasks' : 'Nothing done yet'}</p>
          {/if}
        {/each}
      </div>
    </aside>

    <main>
      {#if message}
        <div class="message">
          <p>{message}</p>
          <button class="close" aria-label="Dismiss" onclick={() => (message = '')}>
            <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" stroke="currentColor" stroke-width="2" /></svg>
          </button>
        </div>
      {/if}

      {#if selected}
        <article class="detail">
          <h1 class:done={isDone(selected)}>{bare(selected)}</h1>
          <div class="assigned">
            {#each selected.assigned ?? [] as p (p.login)}
              <span class="person"><Avatar src={p.avatar} name={p.name || p.login} size={22} />{p.name || p.login}</span>
            {:else}
              <span class="nobody">Nobody assigned</span>
            {/each}
            {#if !isDone(selected)}
              <button class="btn small" onclick={() => assign(!meOnSelected)} disabled={busy === 'assign'}>
                {meOnSelected ? 'Remove me' : 'Assign me'}
              </button>
            {/if}
          </div>
          {#each lines(selected.notes) as l}
            <p class="line">{l}</p>
          {/each}

          <section class="comments">
            {#each selected.comments ?? [] as c}
              <div class="comment">
                {#if c.by}<Avatar src={c.avatar} name={c.name || c.by} size={28} />{/if}
                <div>
                  {#if c.by}<b>{c.name || c.by}</b>{/if}
                  <p>{c.text}</p>
                </div>
              </div>
            {/each}
            <div class="reply">
              <input
                bind:value={comment}
                placeholder="Add a comment"
                aria-label="Add a comment"
                onkeydown={(e) => e.key === 'Enter' && sendComment()}
              />
              {#if comment.trim()}<button class="btn" onclick={sendComment}>Send</button>{/if}
            </div>
          </section>
        </article>
      {:else}
        <div class="home">
          {#if submitInfo?.can}
            <button class="ready" onclick={openSubmit}>
              <span class="ready-title">{submitInfo.title}</span>
              <span class="ready-branch">{submitInfo.branch}</span>
            </button>
          {/if}
          {#each history as c (c.hash)}
            <div class="change">
              <div class="head">
                <span class="subject">{c.subject}</span>
                <span class="when" title={new Date(c.when).toString()}>{c.author} · {stamp(c.when)}</span>
              </div>
              {#each lines(c.body) as l}<p class="body">{l}</p>{/each}
            </div>
          {:else}
            <p class="empty">No updates yet</p>
          {/each}
        </div>
      {/if}
    </main>
  </div>
  {/if}

  {#if settingsOpen}
    <GameSettings onClose={() => (settingsOpen = false)} onSaved={load} onArchived={onBack} />
  {/if}

  {#if submitting}
    <!-- the backdrop closes on a click outside, but not while sending -->
    <div class="backdrop" role="presentation" onclick={(e) => e.target === e.currentTarget && busy !== 'submit' && closeSubmit()}>
      <div class="dialog" role="dialog" aria-modal="true" aria-labelledby="submit-heading">
        <h2 id="submit-heading">{subDone ? 'Sent' : 'Submit your change'}</h2>
        {#if subDone}
          <p class="dialog-note">{subDone}</p>
          <div class="row">
            <button class="btn primary big" onclick={closeSubmit} {@attach (el) => el.focus()}>Done</button>
          </div>
        {:else}
          {#if subError}<p class="dialog-note error">{subError}</p>{/if}
          {#if submitInfo?.can}
            {#if submitInfo.branch}<span class="ready-branch">{submitInfo.branch}</span>{/if}
            <input bind:value={subTitle} aria-label="Title" placeholder="Title" {@attach (el) => el.focus()} />
            <textarea rows="6" bind:value={subBody} aria-label="What changed" placeholder="What changed (optional)"
              onkeydown={(e) => (e.ctrlKey || e.metaKey) && e.key === 'Enter' && sendSubmit()}></textarea>
            <div class="row">
              <button class="btn primary big" onclick={sendSubmit} disabled={busy === 'submit' || !subTitle.trim()}>{busy === 'submit' ? 'Sending...' : 'Send'}</button>
              <button class="btn big" onclick={closeSubmit} disabled={busy === 'submit'}>Cancel</button>
            </div>
          {:else}
            <div class="row">
              <button class="btn big" onclick={closeSubmit} {@attach (el) => el.focus()}>Close</button>
            </div>
          {/if}
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .screen {
    display: flex;
    flex-direction: column;
    height: 100vh;
  }

  /* ---- top bar ---- */
  .game {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 40px;
    padding: 0 8px;
    margin-left: -8px;
    font-size: 16px;
    font-weight: 600;
    max-width: 320px;
    min-width: 0;
  }

  .game span {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }

  .game svg {
    flex: none;
    color: var(--dim);
  }

  .game:hover {
    background: var(--raised);
  }

  .gear {
    flex: none;
    display: grid;
    place-items: center;
    width: 36px;
    height: 36px;
    margin-left: -8px;
    color: var(--dim);
  }

  .gear:hover {
    background: var(--raised);
    color: var(--text);
  }

  .views {
    display: flex;
    padding: 3px;
    background: var(--sunk);
  }

  .views button {
    height: 30px;
    padding: 0 14px;
    font-size: 13px;
    color: var(--dim);
  }

  .views button.on {
    background: var(--raised);
    color: var(--text);
    font-weight: 600;
  }

  .sync {
    flex: 1;
    min-width: max-content;
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 13px;
    color: var(--dim);
    white-space: nowrap;
  }

  .dot {
    width: 6px;
    height: 6px;
    flex: none;
    background: var(--dim);
  }

  .dot.new {
    background: var(--mint);
  }

  .dot.off {
    background: var(--warn);
  }

  .unsaved {
    color: var(--warn);
  }

  .actions {
    display: flex;
    gap: 2px;
  }

  @media (max-width: 1050px) {
    .views button {
      padding: 0 9px;
    }

    .actions .btn {
      padding: 0 10px;
    }

    .sync {
      min-width: fit-content;
      flex-wrap: wrap;
      gap: 2px 6px;
    }

    .sync:has(.btn) {
      min-width: 185px;
    }

    .unsaved {
      flex-basis: 100%;
    }
  }

  .submit-wrap {
    display: flex;
  }

  :global(.btn.submit-ready) {
    background: #e88932;
    color: #21160d;
  }

  :global(.btn.submit-ready:hover:not(:disabled)) {
    background: #f39b45;
  }

  :global(.btn.small) {
    height: 28px;
    padding: 0 10px;
    font-size: 13px;
  }

  :global(.btn.big) {
    height: 44px;
    padding: 0 24px;
    font-size: 15px;
  }

  /* ---- layout ---- */
  .layout {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 360px 1fr;
  }

  aside {
    display: flex;
    flex-direction: column;
    min-height: 0;
    background: var(--sunk);
  }

  .tools {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 24px 24px 16px;
  }

  .tabbar {
    display: flex;
    gap: 8px;
  }

  .tabs {
    flex: 1;
    display: grid;
    grid-template-columns: 1fr 1fr;
    padding: 3px;
    background: var(--bg);
  }

  .tabs button {
    height: 32px;
    font-size: 13px;
    color: var(--dim);
  }

  .tabs button.on {
    background: var(--raised);
    color: var(--text);
    font-weight: 600;
  }

  .add {
    width: 38px;
    display: grid;
    place-items: center;
    background: var(--raised);
  }

  .add:hover {
    background: var(--raised-hi);
  }

  .searchbar {
    display: flex;
    gap: 8px;
  }

  .searchbar input {
    flex: 1;
    min-width: 0;
    height: 36px;
    padding: 0 12px;
    font-size: 14px;
    background: var(--bg);
  }

  .filter {
    height: 36px;
    padding: 0 12px;
    border: 1px solid var(--line);
    color: var(--dim);
    font-size: 13px;
  }

  .filter.on {
    color: var(--text);
    background: var(--raised);
    border-color: var(--raised);
  }

  .filters {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
  }

  .chip {
    height: 28px;
    padding: 0 10px;
    background: var(--bg);
    color: var(--dim);
    font-size: 12px;
  }

  .chip.on {
    background: var(--raised);
    color: var(--text);
    font-weight: 600;
  }

  .cards {
    flex: 1;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    padding-bottom: 16px;
  }

  .card {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 14px 24px;
    text-align: left;
  }

  .card:hover {
    background: var(--bg);
  }

  .card.picked {
    background: var(--raised);
    box-shadow: inset 3px 0 0 var(--primary);
  }

  .card .title {
    font-size: 15px;
    line-height: 1.35;
  }

  .card.picked .title {
    font-weight: 600;
  }

  .card.done .title {
    color: var(--dim);
  }

  .meta {
    font-size: 13px;
    color: var(--dim);
  }

  .adding {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 0 24px 16px;
  }

  .adding input {
    height: 40px;
    background: var(--bg);
  }

  .adding textarea {
    background: var(--bg);
    resize: vertical;
  }

  .row {
    display: flex;
    gap: 2px;
  }

  .empty {
    color: var(--dim);
    font-size: 14px;
    text-align: center;
    margin: 32px 0;
  }

  .inline-link {
    color: var(--mint);
    text-decoration: underline;
    padding: 0;
  }

  /* ---- right side ---- */
  main {
    min-height: 0;
    overflow-y: auto;
    padding: 40px 56px;
  }

  .message {
    display: flex;
    align-items: flex-start;
    gap: 12px;
    max-width: 680px;
    margin-bottom: 32px;
    padding: 12px 12px 12px 16px;
    background: var(--raised);
  }

  .message p {
    flex: 1;
    margin: 4px 0;
    font-size: 14px;
    line-height: 1.5;
    color: var(--soft);
    white-space: pre-wrap;
  }

  .close {
    width: 28px;
    height: 28px;
    display: grid;
    place-items: center;
    color: var(--dim);
  }

  /* ---- submit pop-up ---- */
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    padding: 24px;
    background: rgb(0 0 0 / 0.55);
  }

  .dialog {
    display: flex;
    flex-direction: column;
    gap: 12px;
    width: 100%;
    max-width: 560px;
    padding: 28px 32px 32px;
    background: var(--bg);
    border: 1px solid var(--line);
    box-shadow: 0 16px 48px rgb(0 0 0 / 0.4);
  }

  .dialog h2 {
    margin: 0 0 4px;
    font-size: 20px;
    font-weight: 700;
  }

  .dialog textarea {
    resize: vertical;
  }

  .dialog-note {
    margin: 0;
    font-size: 14px;
    line-height: 1.5;
    color: var(--soft);
    white-space: pre-wrap;
  }

  .dialog-note.error {
    color: var(--warn);
  }

  .row :global(.btn.big) {
    margin-top: 8px;
  }

  .detail {
    max-width: 680px;
  }

  h1 {
    margin: 0 0 20px;
    font-size: 30px;
    font-weight: 700;
    letter-spacing: -0.4px;
    line-height: 1.2;
  }

  h1.done {
    color: var(--dim);
  }

  .assigned {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 14px;
    margin: -8px 0 20px;
    font-size: 14px;
  }

  .person {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .nobody {
    color: var(--dim);
  }

  .line {
    margin: 0 0 8px;
    font-size: 16px;
    line-height: 1.65;
    color: var(--soft);
    white-space: pre-wrap;
  }

  .comments {
    display: flex;
    flex-direction: column;
    gap: 20px;
    margin-top: 32px;
    padding-top: 24px;
    border-top: 1px solid var(--line);
  }

  .comment {
    display: flex;
    align-items: flex-start;
    gap: 12px;
    font-size: 15px;
    line-height: 1.5;
  }

  .comment b {
    font-weight: 600;
  }

  .comment p {
    margin: 2px 0 0;
    color: var(--soft);
  }

  .reply {
    display: flex;
    gap: 2px;
  }

  .reply input {
    flex: 1;
    min-width: 0;
  }

  .reply :global(.btn) {
    height: 44px;
  }

  .home {
    display: flex;
    flex-direction: column;
    max-width: 680px;
  }

  .ready {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 24px;
    padding: 20px 24px;
    text-align: left;
    background: var(--raised);
    box-shadow: inset 3px 0 0 var(--mint);
  }

  .ready:hover {
    background: var(--raised-hi);
  }

  .ready-title {
    font-size: 16px;
    font-weight: 600;
  }

  .ready-branch {
    font-family: var(--mono);
    font-size: 12px;
    color: var(--dim);
  }

  .change {
    padding: 16px 0;
    border-bottom: 1px solid var(--line);
  }

  .head {
    display: flex;
    justify-content: space-between;
    gap: 16px;
  }

  .subject {
    font-size: 15px;
    font-weight: 600;
  }

  .when {
    flex: none;
    font-size: 13px;
    color: var(--dim);
  }

  .body {
    margin: 4px 0 0;
    font-size: 14px;
    line-height: 1.5;
    color: var(--muted);
  }
</style>
