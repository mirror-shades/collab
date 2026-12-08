<script>
  import { onMount } from 'svelte'

  let status = $state(null)
  let tasks = $state([])
  let message = $state('')
  let showTasks = $state(false)
  let newTitle = $state('')

  const api = () => (typeof window !== 'undefined' ? window.go?.main?.App : undefined)

  onMount(async () => {
    if (!api()) {
      message = 'Open this window through the collab app.'
      return
    }
    await refresh()
  })

  async function refresh() {
    const a = api()
    if (!a) return
    status = await a.Status()
    tasks = await a.Tasks()
  }

  async function run(fn) {
    try {
      message = await fn()
      await refresh()
    } catch (e) {
      message = String(e?.message ?? e)
    }
  }

  const play = () => run(() => api().Play())
  const update = () => run(() => api().Update())

  async function addTask() {
    const title = newTitle.trim()
    if (!title) return
    await run(() => api().AddTask(title))
    newTitle = ''
  }

  async function startTask(id) {
    await run(() => api().StartTask(id))
    showTasks = false
  }

  const open = $derived(tasks.filter((t) => !/done|complete/i.test(t.status || '')))
</script>

<main>
  <header>
    <h1>{status?.game || 'collab'}</h1>
    <p class="meta">
      {#if status?.branch}on {status.branch}{/if}
      {#if status?.assistant} · {status.assistant}{/if}
      {#if status?.engineMissing} · game engine missing{/if}
    </p>
  </header>

  <section class="actions">
    <button class="primary" onclick={play}>Play</button>
    <button onclick={update}>Update</button>
    <button onclick={() => (showTasks = !showTasks)}>Work on something</button>
  </section>

  {#if message}<p class="message">{message}</p>{/if}

  {#if showTasks}
    <section class="tasks">
      {#each open as t (t.id)}
        <div class="task">
          <span class="title">{t.title}</span>
          {#if t.claimed_by}
            <small>{t.claimed_by}</small>
          {:else}
            <button onclick={() => startTask(t.id)}>Start</button>
          {/if}
        </div>
      {:else}
        <p class="empty">Nothing to do yet.</p>
      {/each}

      <div class="new">
        <input
          bind:value={newTitle}
          placeholder="Describe an idea..."
          onkeydown={(e) => e.key === 'Enter' && addTask()}
        />
        <button onclick={addTask}>Add</button>
      </div>
    </section>
  {/if}
</main>

<style>
  :global(body) {
    margin: 0;
    background: #141418;
    color: #e8e8ee;
    font-family: 'Segoe UI', system-ui, sans-serif;
  }

  main {
    max-width: 640px;
    margin: 0 auto;
    padding: 48px 24px;
  }

  header h1 {
    margin: 0;
    font-size: 28px;
    font-weight: 600;
  }

  .meta {
    margin: 6px 0 0;
    color: #8b8b98;
    font-size: 14px;
  }

  .actions {
    display: grid;
    gap: 12px;
    margin: 36px 0 20px;
  }

  button {
    padding: 14px 18px;
    border: 1px solid #2e2e38;
    border-radius: 10px;
    background: #1e1e26;
    color: #e8e8ee;
    font-size: 16px;
    cursor: pointer;
    text-align: left;
  }

  button:hover {
    border-color: #4a4a5a;
  }

  button.primary {
    background: #2b5cff;
    border-color: #2b5cff;
    color: white;
  }

  .message {
    padding: 12px 14px;
    border-radius: 8px;
    background: #1e1e26;
    color: #b9b9c8;
    font-size: 14px;
  }

  .tasks {
    margin-top: 16px;
    display: grid;
    gap: 8px;
  }

  .task {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 12px;
    background: #1a1a22;
    border-radius: 8px;
  }

  .task button {
    padding: 6px 12px;
    font-size: 13px;
  }

  .task small {
    color: #8b8b98;
  }

  .empty {
    color: #8b8b98;
    font-size: 14px;
  }

  .new {
    display: flex;
    gap: 8px;
    margin-top: 8px;
  }

  .new input {
    flex: 1;
    padding: 12px;
    border-radius: 8px;
    border: 1px solid #2e2e38;
    background: #1a1a22;
    color: #e8e8ee;
    font-size: 14px;
  }
</style>
