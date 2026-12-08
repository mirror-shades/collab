<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'

  let { onDone } = $props()

  let tools = $state([])
  let harness = $state('claude')
  let customCmd = $state('')
  let devDir = $state('')
  let error = $state('')
  let saving = $state(false)

  onMount(async () => {
    const s = await api().GetSetup()
    tools = s.tools
    harness = s.harness
    devDir = s.devDir
    if (s.harness === 'custom') customCmd = s.harnessCmd
  })

  async function browse() {
    try {
      const dir = await api().ChooseFolder(devDir)
      if (dir) devDir = dir
    } catch (e) {
      error = errText(e)
    }
  }

  async function go() {
    error = ''
    saving = true
    try {
      await api().SaveSetup(harness, customCmd, devDir)
      onDone()
    } catch (e) {
      error = errText(e)
    } finally {
      saving = false
    }
  }
</script>

<div class="page">
  <section class="box">
    <h1>Setup</h1>

    <div class="grid">
      <label for="app">Choose your app:</label>
      <select id="app" bind:value={harness}>
        {#each tools as t (t.id)}
          <option value={t.id}>{t.name}</option>
        {/each}
      </select>

      {#if harness === 'custom'}
        <label for="cmd">Command to start it:</label>
        <input id="cmd" bind:value={customCmd} placeholder="e.g. aider" />
      {/if}

      <label for="dir">Choose your dev folder:</label>
      <div class="folder">
        <input id="dir" bind:value={devDir} />
        <button onclick={browse}>Browse</button>
      </div>
    </div>

    <p class="hint">
      {#if harness === 'custom'}
        Make sure the command works in a terminal.
      {:else}
        If it isn't installed yet, Build installs it the first time.
      {/if}
    </p>

    {#if error}<p class="error">{error}</p>{/if}

    <button class="go" onclick={go} disabled={saving}>Go</button>
  </section>
</div>

<style>
  .page {
    min-height: 100vh;
    display: grid;
    place-items: center;
    padding: 24px;
  }

  .box {
    width: min(760px, 100%);
    padding: 40px 48px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 48px;
    text-align: center;
  }

  h1 {
    margin: 0 0 28px;
    font-size: 24px;
    font-weight: 500;
  }

  .grid {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 12px 16px;
    align-items: center;
    max-width: 520px;
    margin: 0 auto;
    text-align: left;
  }

  .folder {
    display: flex;
    gap: 8px;
  }

  .folder input {
    flex: 1;
    min-width: 0;
  }

  .folder button {
    padding: 0 14px;
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: 8px;
  }

  .hint {
    margin: 16px 0 0;
    color: var(--dim);
    font-size: 13px;
  }

  .error {
    color: #ff8a8a;
    font-size: 14px;
  }

  .go {
    margin-top: 24px;
    padding: 10px 40px;
    background: var(--accent);
    border: none;
    border-radius: 10px;
    color: white;
    font-size: 16px;
  }

  .go:disabled {
    opacity: 0.6;
  }
</style>
