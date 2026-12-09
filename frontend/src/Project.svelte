<script>
  import { onMount } from 'svelte'
  import { api, errText, ago } from './api.js'
  import Avatar from './Avatar.svelte'

  let { onBack, onSetup } = $props()

  // who claimed a task, for showing: several accounts can share a name
  const claimer = (t) => t.claimed_name || t.claimed_by

  let status = $state(null)
  let tasks = $state([])
  let history = $state([])
  let sync = $state(null)
  let checking = $state(false)
  let now = $state(Date.now())

  let selectedId = $state('')
  let message = $state('')
  let busy = $state('') // play | build | update | submit | ''

  // submitting: the form replaces the right side while open
  let submitInfo = $state(null)
  let submitting = $state(false)
  let subTitle = $state('')
  let subBody = $state('')

  let adding = $state(false)
  let newTitle = $state('')
  let comment = $state('')

  // sidebar: tab, search and filters
  let tab = $state('active') // active | completed
  let query = $state('')
  let kind = $state('') // '' = all kinds, else a lowercased title prefix such as "bug"
  let who = $state('') // '' | mine | free
  let searchBox = $state(null)

  const isDone = (t) => /done|complete|closed|✓/i.test(t.status || '') // keep in step with tasks.Done
  // kindOf reads the "Bug:" / "Feature:" style prefix of a title.
  const kindOf = (t) => {
    const m = /^\s*([a-z][\w ]{0,15}?)\s*:/i.exec(t.title || '')
    return m ? m[1].toLowerCase() : 'other'
  }
  const label = (k) => (k === 'other' ? 'Other' : k[0].toUpperCase() + k.slice(1))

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
      if (who === 'mine' && (t.claimed_by || '').toLowerCase() !== me) return false
      if (who === 'free' && t.claimed_by) return false
      if (!q) return true
      const text = [t.title, t.notes, t.claimed_by, t.claimed_name, ...(t.comments ?? []).map((c) => `${c.by} ${c.name ?? ''} ${c.text}`)]
      return text.join('\n').toLowerCase().includes(q)
    })
  })
  const filtering = $derived(!!(query.trim() || kind || who))
  const clearFilters = () => ((query = ''), (kind = ''), (who = ''))

  const selected = $derived(tasks.find((t) => t.id === selectedId))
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
    const onKey = (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
        e.preventDefault()
        searchBox?.focus()
      } else if (e.key === 'Escape' && !/INPUT|TEXTAREA|SELECT/.test(e.target?.tagName)) {
        selectedId = ''
      }
    }
    window.addEventListener('keydown', onKey)
    return () => {
      clearInterval(tick)
      clearInterval(poll)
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
    if (!submitInfo.can) {
      message = submitInfo.reason
      return
    }
    subTitle = submitInfo.title
    subBody = ''
    submitting = true
  }

  async function sendSubmit() {
    await act('submit', async () => {
      const m = await api().Submit(subTitle, subBody)
      submitting = false
      await check()
      return m
    })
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

  async function addTask() {
    const title = newTitle.trim()
    if (!title) return
    await act('', () => api().AddTask(title))
    newTitle = ''
    adding = false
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

<div class="layout">
  <aside>
    <button class="big" onclick={play} disabled={busy === 'play'}>
      {busy === 'play' ? 'STARTING...' : 'PLAY'}
      {#if status?.engineMissing && busy !== 'play'}<small>downloads the game engine first</small>{/if}
    </button>
    <button class="big" onclick={build} disabled={busy === 'build'}>
      BUILD
      <small>
        {#if buildTask}work on “{buildTask.title}”{:else}open {status?.assistant || 'your assistant'}{/if}
      </small>
    </button>

    <button class="big" onclick={openSubmit} disabled={busy === 'submit'} class:ready={submitInfo?.can}>
      {busy === 'submit' ? 'SENDING...' : 'SUBMIT'}
      <small>{submitInfo?.can ? 'your change is ready to send' : 'send your change to the team'}</small>
    </button>

    <div class="tools">
      <div class="tabs" role="tablist">
        <button role="tab" aria-selected={tab === 'active'} class:on={tab === 'active'} onclick={() => (tab = 'active')}>
          Active <span class="count">{active.length}</span>
        </button>
        <button
          role="tab"
          aria-selected={tab === 'completed'}
          class:on={tab === 'completed'}
          onclick={() => ((tab = 'completed'), (adding = false))}
        >
          Completed <span class="count">{completed.length}</span>
        </button>
        <button class="new-btn" onclick={startAdding} title="New task">+ New</button>
      </div>

      <input
        class="search"
        type="search"
        bind:this={searchBox}
        bind:value={query}
        placeholder="Search tasks (Ctrl+F)"
        onkeydown={(e) => e.key === 'Escape' && (query = '')}
      />

      <div class="filters">
        <div class="chips">
          <button class="chip" class:on={kind === ''} onclick={() => (kind = '')}>All</button>
          {#each kinds as k (k)}
            <button class="chip" class:on={kind === k} onclick={() => (kind = kind === k ? '' : k)}>{label(k)}</button>
          {/each}
        </div>
        <select bind:value={who} aria-label="Who is working on it">
          <option value="">Anyone</option>
          <option value="mine">Mine</option>
          <option value="free">Unclaimed</option>
        </select>
      </div>
    </div>

    <div class="cards">
      {#if adding}
        <div class="card new">
          <input
            bind:value={newTitle}
            placeholder="Bug: … or Feature: …"
            {@attach (el) => el.focus()}
            onkeydown={(e) => (e.key === 'Enter' ? addTask() : e.key === 'Escape' && (adding = false))}
          />
          <div class="row">
            <button onclick={addTask}>Add</button>
            <button class="plain" onclick={() => (adding = false)}>Cancel</button>
          </div>
        </div>
      {/if}

      {#each shown as t (t.id)}
        <button class="card" class:picked={t.id === selectedId} class:done={isDone(t)} onclick={() => pick(t)}>
          <span class="title">{t.title}</span>
          {#if t.notes}<span class="notes">{t.notes}</span>{/if}
          {#if isDone(t)}
            <span class="who">
              {#if t.claimed_by}<Avatar src={t.claimed_avatar} name={claimer(t)} size={16} />{/if}
              done{t.claimed_by ? ` by ${claimer(t)}` : ''}
            </span>
          {:else if t.claimed_by}
            <span class="who"><Avatar src={t.claimed_avatar} name={claimer(t)} size={16} /> {claimer(t)} is on it</span>
          {/if}
        </button>
      {:else}
        {#if filtering}
          <p class="empty">No tasks match. <button class="inline-link" onclick={clearFilters}>Clear search</button></p>
        {:else if tab === 'active'}
          <p class="empty">Nothing to do yet. Press + New to add an idea.</p>
        {:else}
          <p class="empty">Nothing finished yet.</p>
        {/if}
      {/each}
    </div>
  </aside>

  <main>
    <section class="panel">
      <nav>
        <button class="link" onclick={onBack}>Projects</button>
        <button class="link" onclick={onSetup}>Setup</button>
      </nav>

      <h1>{status?.game ?? ''}</h1>
      <p class="meta">{status?.assistant || 'No assistant'} @ {status?.dir ?? ''}</p>
      <p class="meta">
        {#if !sync}
          Checking for updates...
        {:else if sync.state === 'behind'}
          {sync.behind} new update{sync.behind === 1 ? '' : 's'} from the team
          <button class="inline" onclick={update} disabled={busy === 'update'}>
            {busy === 'update' ? 'getting...' : 'get them'}
          </button>
        {:else if sync.state === 'current'}
          Up to date (last checked {ago(sync.checked, now)})
        {:else if sync.state === 'offline'}
          Can't reach the server (last checked {ago(sync.checked, now)})
        {:else}
          Not on the studio server
        {/if}
        {#if sync?.dirty} · you have unsaved work{/if}
      </p>

      {#if message}<p class="message">{message}</p>{/if}

      <div class="body">
        {#if submitting}
          <h2>Send your change to the team</h2>
          <p class="dim">It goes into the shared game, and the task is marked done.</p>
          <div class="form">
            <label for="st">Title</label>
            <input id="st" bind:value={subTitle} />
            <label for="sb">What changed (optional)</label>
            <textarea id="sb" rows="5" bind:value={subBody} placeholder="e.g. The jump is snappier and the double jump works again."></textarea>
            <div class="reply">
              <button onclick={sendSubmit} disabled={busy === 'submit'}>{busy === 'submit' ? 'Sending...' : 'Send'}</button>
              <button class="plain" onclick={() => (submitting = false)}>Cancel</button>
            </div>
          </div>
        {:else if selected}
          <h2>{selected.title}</h2>
          {#if isDone(selected)}
            <p class="dim who">
              {#if selected.claimed_by}<Avatar src={selected.claimed_avatar} name={claimer(selected)} size={20} />{/if}
              Done{selected.claimed_by ? ` by ${claimer(selected)}` : ''}
            </p>
          {:else if selected.claimed_by}
            <p class="dim who"><Avatar src={selected.claimed_avatar} name={claimer(selected)} size={20} /> {claimer(selected)} is on it</p>
          {/if}
          {#each lines(selected.notes) as l}
            <p class="line">{l}</p>
          {:else}
            <p class="dim">No details yet.</p>
          {/each}

          <div class="comments">
            {#each selected.comments ?? [] as c}
              <div class="comment">
                {#if c.by}<Avatar src={c.avatar} name={c.name || c.by} size={24} />{/if}
                <p>{#if c.by}<b>{c.name || c.by}:</b>{' '}{/if}{c.text}</p>
              </div>
            {/each}
            <div class="reply">
              <input
                bind:value={comment}
                placeholder="Say something about this..."
                onkeydown={(e) => e.key === 'Enter' && sendComment()}
              />
              <button onclick={sendComment}>Send</button>
            </div>
          </div>
        {:else}
          <h2>Previous updates:</h2>
          {#each history as c (c.hash)}
            <div class="change">
              <p class="subject">{c.subject}</p>
              {#each lines(c.body) as l}<p class="line">{l}</p>{/each}
              <p class="dim small">{c.author} · {c.when}</p>
            </div>
          {:else}
            <p class="dim">Nothing yet. Pick an idea on the left and press BUILD.</p>
          {/each}
        {/if}
      </div>
    </section>
  </main>
</div>

<style>
  .layout {
    display: grid;
    grid-template-columns: 320px 1fr;
    height: 100vh;
  }

  aside {
    display: flex;
    flex-direction: column;
    border-right: 1px solid var(--line);
    min-height: 0;
  }

  .big {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 4px;
    padding: 16px;
    background: none;
    border: none;
    border-bottom: 1px solid var(--line);
    font-size: 28px;
    letter-spacing: 2px;
  }

  .big:hover {
    background: var(--panel);
  }

  .big.ready {
    color: var(--pick-line);
  }

  .form {
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-width: 560px;
  }

  .form label {
    color: var(--dim);
    font-size: 13px;
  }

  .form textarea {
    resize: vertical;
  }

  .form .reply button.plain {
    background: none;
    border: 1px solid var(--line);
    color: var(--dim);
  }

  .big:disabled {
    opacity: 0.6;
  }

  .big small {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--dim);
    font-size: 12px;
    letter-spacing: 0;
  }

  .tools {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 14px 16px 4px;
  }

  .tabs {
    display: flex;
    align-items: center;
    gap: 4px;
    border-bottom: 1px solid var(--line);
  }

  .tabs [role='tab'] {
    padding: 8px 10px;
    margin-bottom: -1px;
    background: none;
    border: none;
    border-bottom: 2px solid transparent;
    color: var(--dim);
    font-size: 14px;
  }

  .tabs [role='tab'].on {
    color: var(--text);
    border-bottom-color: var(--accent);
  }

  .count {
    margin-left: 2px;
    padding: 0 6px;
    border-radius: 8px;
    background: var(--card);
    font-size: 12px;
  }

  .new-btn {
    margin-left: auto;
    margin-bottom: 4px;
    padding: 5px 12px;
    background: var(--accent);
    border: none;
    border-radius: 8px;
    color: white;
    font-size: 13px;
  }

  .search {
    width: 100%;
    padding: 8px 12px;
    font-size: 14px;
  }

  .filters {
    display: flex;
    align-items: flex-start;
    gap: 8px;
  }

  .chips {
    flex: 1;
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .chip {
    padding: 3px 10px;
    background: none;
    border: 1px solid var(--line);
    border-radius: 12px;
    color: var(--dim);
    font-size: 12px;
  }

  .chip.on {
    background: var(--card);
    border-color: var(--line-hi);
    color: var(--text);
  }

  .filters select {
    padding: 3px 6px;
    font-size: 12px;
  }

  .empty {
    color: var(--dim);
    font-size: 14px;
    text-align: center;
  }

  .inline-link {
    background: none;
    border: none;
    padding: 0;
    color: var(--text);
    text-decoration: underline;
  }

  .card.done .title {
    color: var(--dim);
    text-decoration: line-through;
  }

  .cards {
    flex: 1;
    overflow-y: auto;
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 14px 18px;
    text-align: left;
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: 18px;
  }

  .card:hover {
    border-color: var(--line-hi);
  }

  .card.picked {
    background: var(--pick);
    border-color: var(--pick-line);
  }

  .card .title {
    font-size: 15px;
  }

  .card .notes {
    padding-left: 12px;
    color: #c4c4d0;
    font-size: 14px;
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .card .who {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--dim);
    font-size: 12px;
  }

  .who {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .card.new .row {
    display: flex;
    gap: 8px;
  }

  .card.new .row button {
    padding: 6px 14px;
    background: var(--accent);
    border: none;
    border-radius: 8px;
    color: white;
  }

  .card.new .row .plain {
    background: none;
    color: var(--dim);
  }

  main {
    padding: 24px;
    min-height: 0;
  }

  .panel {
    position: relative;
    height: 100%;
    display: flex;
    flex-direction: column;
    padding: 28px 56px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 48px;
    min-height: 0;
  }

  nav {
    position: absolute;
    top: 22px;
    right: 40px;
    display: flex;
    gap: 16px;
  }

  .link {
    background: none;
    border: none;
    color: var(--dim);
    font-size: 13px;
  }

  .link:hover {
    color: var(--text);
  }

  h1 {
    margin: 0 0 10px;
    font-size: 22px;
    font-weight: 500;
    text-decoration: underline;
    text-underline-offset: 4px;
  }

  .meta {
    margin: 2px 0;
    font-size: 16px;
  }

  .inline {
    padding: 2px 10px;
    margin-left: 6px;
    background: var(--accent);
    border: none;
    border-radius: 6px;
    color: white;
    font-size: 13px;
  }

  .message {
    margin: 14px 0 0;
    padding: 10px 14px;
    border-radius: 8px;
    background: var(--card);
    color: #b9b9c8;
    font-size: 14px;
  }

  .body {
    flex: 1;
    overflow-y: auto;
    margin-top: 28px;
    padding-right: 8px;
  }

  h2 {
    margin: 0 0 14px;
    font-size: 16px;
    font-weight: 500;
  }

  .line {
    margin: 4px 0;
    font-size: 14px;
    white-space: pre-wrap;
  }

  .dim {
    color: var(--dim);
    font-size: 14px;
  }

  .small {
    margin: 6px 0 0;
    font-size: 12px;
  }

  .change {
    margin-bottom: 26px;
  }

  .subject {
    margin: 0 0 6px;
    font-size: 15px;
  }

  .comments {
    margin-top: 40px;
  }

  .comment {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    margin: 0 0 18px;
    font-size: 14px;
    line-height: 1.5;
  }

  .comment p {
    margin: 0;
  }

  .reply {
    display: flex;
    gap: 8px;
  }

  .reply input {
    flex: 1;
  }

  .reply button {
    padding: 0 16px;
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: 8px;
  }
</style>
