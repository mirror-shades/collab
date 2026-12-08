<script>
  import { onMount } from 'svelte'
  import { api, errText, ago } from './api.js'

  let { onBack, onSetup } = $props()

  let status = $state(null)
  let tasks = $state([])
  let history = $state([])
  let sync = $state(null)
  let checking = $state(false)
  let now = $state(Date.now())

  let selectedId = $state('')
  let message = $state('')
  let busy = $state('') // play | build | update | ''

  let adding = $state(false)
  let newTitle = $state('')
  let comment = $state('')

  const open = $derived(tasks.filter((t) => !/done|complete|✓/i.test(t.status || '')))
  const selected = $derived(open.find((t) => t.id === selectedId))

  onMount(() => {
    load()
    check()
    const tick = setInterval(() => (now = Date.now()), 1000)
    const poll = setInterval(check, 60_000)
    const onKey = (e) => e.key === 'Escape' && (selectedId = '')
    window.addEventListener('keydown', onKey)
    return () => {
      clearInterval(tick)
      clearInterval(poll)
      window.removeEventListener('keydown', onKey)
    }
  })

  async function load() {
    const a = api()
    ;[status, tasks, history] = await Promise.all([a.Status(), a.Tasks(), a.History()])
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
  const build = () => act('build', () => api().Build(selected?.id ?? ''))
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
        {#if selected}work on “{selected.title}”{:else}open {status?.assistant || 'your assistant'}{/if}
      </small>
    </button>

    <div class="cards">
      {#each open as t (t.id)}
        <button class="card" class:picked={t.id === selectedId} onclick={() => pick(t)}>
          <span class="title">{t.title}</span>
          {#if t.notes}<span class="notes">{t.notes}</span>{/if}
          {#if t.claimed_by}<span class="who">{t.claimed_by} is on it</span>{/if}
        </button>
      {/each}

      {#if adding}
        <div class="card new">
          <!-- svelte-ignore a11y_autofocus -->
          <input
            bind:value={newTitle}
            placeholder="Bug: … or Feature: …"
            autofocus
            onkeydown={(e) => (e.key === 'Enter' ? addTask() : e.key === 'Escape' && (adding = false))}
          />
          <div class="row">
            <button onclick={addTask}>Add</button>
            <button class="plain" onclick={() => (adding = false)}>Cancel</button>
          </div>
        </div>
      {:else}
        <button class="card add" onclick={() => (adding = true)}>+ New idea</button>
      {/if}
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
          Only on this computer
        {/if}
        {#if sync?.dirty} · you have unsaved work{/if}
      </p>

      {#if message}<p class="message">{message}</p>{/if}

      <div class="body">
        {#if selected}
          <h2>{selected.title}</h2>
          {#if selected.claimed_by}<p class="dim">{selected.claimed_by} is on it</p>{/if}
          {#each lines(selected.notes) as l}
            <p class="line">{l}</p>
          {:else}
            <p class="dim">No details yet.</p>
          {/each}

          <div class="comments">
            {#each selected.comments ?? [] as c}
              <p class="comment">{#if c.by}<b>{c.by}:</b>{' '}{/if}{c.text}</p>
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
    padding: 22px 16px;
    background: none;
    border: none;
    border-bottom: 1px solid var(--line);
    font-size: 30px;
    letter-spacing: 2px;
  }

  .big:hover {
    background: var(--panel);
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
    color: var(--dim);
    font-size: 12px;
  }

  .card.add {
    align-items: center;
    color: var(--dim);
    border-style: dashed;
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
    margin: 0 0 18px;
    font-size: 14px;
    line-height: 1.5;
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
