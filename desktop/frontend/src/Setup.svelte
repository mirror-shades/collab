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
  let name = $state('')
  let needs = $state(null) // { git } once checked
  let gitMsg = $state('')
  let hadShortcut = $state(true)
  let shortcut = $state(true)
  let joined = $state(true)
  let server = $state('')
  let invite = $state('')

  async function checkNeeds() {
    needs = await api().Requirements()
    if (!needs.git) gitMsg = ''
  }

  async function installGit() {
    try {
      gitMsg = await api().InstallGit()
    } catch (e) {
      gitMsg = errText(e)
    }
  }

  onMount(async () => {
    checkNeeds()
    hadShortcut = await api().HasShortcut()
    name = (await api().Status()).me
    const s = await api().GetSetup()
    tools = s.tools
    harness = s.harness
    devDir = s.devDir
    joined = s.joined
    server = s.server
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
      if (needs?.git) throw new Error('Install Git first (the button above).')
      await api().SetName(name)
      await api().SaveSetup(harness, customCmd, devDir)
      if (!joined && invite.trim()) {
        try {
          await api().JoinServer(invite, name)
        } catch (e) {
          throw new Error(`Saved, but joining the server failed: ${errText(e)}`)
        }
      }
      if (!hadShortcut && shortcut) {
        try {
          await api().AddShortcut()
        } catch (e) {
          console.warn(errText(e)) // not worth stopping setup for
        }
      }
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

    {#if needs?.git}
      <div class="need">
        <p><b>Git is missing.</b> collab uses it to share the game with your team.</p>
        <div class="row">
          <button class="go small" onclick={installGit}>Install Git</button>
          <button class="plain" onclick={checkNeeds}>Check again</button>
        </div>
        {#if gitMsg}<p class="hint">{gitMsg}</p>{/if}
      </div>
    {/if}

    <div class="grid">
      <label for="name">Your name:</label>
      <input id="name" bind:value={name} placeholder="what the team calls you" />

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

      {#if joined}
        <span>Server:</span>
        <span class="dim">{server}</span>
      {:else}
        <label for="inv">Invite link:</label>
        <input id="inv" bind:value={invite} placeholder="optional: from your group, to see every game" />
      {/if}
    </div>

    <p class="hint">
      {#if harness === 'custom'}
        Make sure the command works in a terminal.
      {:else}
        Anything missing (your assistant, the game engine) is installed automatically the first time it's needed.
      {/if}
    </p>

    {#if !hadShortcut}
      <div><label class="check"><input type="checkbox" bind:checked={shortcut} /> Put a collab shortcut on my desktop</label></div>
    {/if}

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

  .dim {
    color: var(--dim);
  }

  .need {
    max-width: 520px;
    margin: 0 auto 24px;
    padding: 14px 18px;
    border: 1px solid var(--pick-line);
    background: var(--pick);
    border-radius: 12px;
  }

  .need p {
    margin: 0 0 10px;
  }

  .row {
    display: flex;
    gap: 10px;
    justify-content: center;
    align-items: center;
  }

  .go.small {
    margin: 0;
    padding: 6px 18px;
    font-size: 14px;
  }

  .plain {
    background: none;
    border: 1px solid var(--line);
    border-radius: 10px;
    padding: 6px 14px;
  }

  .check {
    display: inline-flex;
    gap: 8px;
    align-items: center;
    margin-top: 16px;
    color: var(--dim);
    font-size: 14px;
  }

  .go:disabled {
    opacity: 0.6;
  }
</style>
