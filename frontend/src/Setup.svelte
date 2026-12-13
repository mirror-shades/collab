<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'

  // invite: the code from the invite screen, redeemed when Go is pressed;
  // onBadInvite sends you back there if the server refuses it
  let { onDone, invite = '', onBadInvite } = $props()

  let tools = $state([])
  let harness = $state('claude')
  let terminal = $state('')
  let devDir = $state('')
  let error = $state('')
  let saving = $state(false)
  let name = $state('')
  let needs = $state(null) // { git, lfs } once checked
  let gitMsg = $state('')
  let lfsMsg = $state('')
  let hadShortcut = $state(true)
  let shortcut = $state(true)
  let joined = $state(true)
  let server = $state('')

  async function checkNeeds() {
    needs = await api().Requirements()
    if (!needs.git) gitMsg = ''
    if (!needs.lfs) lfsMsg = ''
  }

  async function installLFS() {
    try {
      lfsMsg = await api().InstallLFS()
    } catch (e) {
      lfsMsg = errText(e)
    }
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
    const s = await api().GetSetup()
    // before joining, the name is only the computer's account name: leave the
    // box empty so the placeholder shows
    if (s.joined) name = s.name
    tools = s.tools
    harness = s.harness
    terminal = s.terminal
    devDir = s.devDir
    joined = s.joined
    server = s.server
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
      if (needs?.lfs) throw new Error('Install Git LFS first (the button above).')
      if (!joined) {
        if (!name.trim()) throw new Error('Type your name.')
        try {
          await api().JoinServer(invite, name)
        } catch (e) {
          const msg = errText(e)
          if (/invite/i.test(msg) && onBadInvite) return onBadInvite(msg)
          throw e
        }
        joined = true
      }
      await api().SetName(name)
      await api().SaveSetup(harness, devDir, terminal)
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
    {#if needs?.git}
      <div class="need">
        <p>Git is missing. collab needs it to share the game.</p>
        <div class="row">
          <button class="btn primary" onclick={installGit}>Install Git</button>
          <button class="btn" onclick={checkNeeds}>Check again</button>
        </div>
        {#if gitMsg}<p class="hint">{gitMsg}</p>{/if}
      </div>
    {:else if needs?.lfs}
      <div class="need">
        <p>Git LFS is missing. collab needs it to share the game's art, sounds and models.</p>
        <div class="row">
          <button class="btn primary" onclick={installLFS}>Install Git LFS</button>
          <button class="btn" onclick={checkNeeds}>Check again</button>
        </div>
        {#if lfsMsg}<p class="hint">{lfsMsg}</p>{/if}
      </div>
    {/if}

    <input aria-label="Your name" bind:value={name} placeholder="Your name" />

    <select aria-label="Your assistant" bind:value={harness}>
      {#each tools as t (t.id)}
        <option value={t.id}>{t.name}</option>
      {/each}
    </select>

    <div class="folder">
      <input aria-label="Games folder" bind:value={devDir} placeholder="Games folder" />
      <button class="btn" onclick={browse}>Browse</button>
    </div>

    <input aria-label="Terminal" bind:value={terminal} placeholder="Terminal (optional)" />
    <p class="hint">The command that opens your terminal, such as wt.exe, kitty -e or open -a iTerm. Empty uses the system one.</p>

    {#if joined && server}<span class="dim">{server}</span>{/if}

    {#if !hadShortcut}
      <label class="check"><input type="checkbox" bind:checked={shortcut} /> Desktop shortcut</label>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}

    <button class="btn primary go" onclick={go} disabled={saving}>{saving ? 'Saving...' : 'Continue'}</button>
    <p class="hint">The game engine and assistant download if missing.</p>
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
    width: min(440px, 100%);
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .folder {
    display: flex;
    gap: 2px;
  }

  .folder input {
    flex: 1;
    min-width: 0;
  }

  .folder :global(.btn) {
    height: 44px;
  }

  .go {
    height: 48px;
    margin-top: 8px;
    font-size: 16px;
  }

  .hint,
  .dim {
    margin: 0;
    color: var(--dim);
    font-size: 13px;
  }

  .need {
    margin-bottom: 12px;
    padding: 16px;
    background: var(--raised);
    box-shadow: inset 3px 0 0 var(--warn-line);
  }

  .need p {
    margin: 0 0 12px;
  }

  .need .hint {
    margin: 12px 0 0;
  }

  .row {
    display: flex;
    gap: 2px;
  }

  .check {
    display: flex;
    gap: 10px;
    align-items: center;
    font-size: 14px;
    color: var(--muted);
  }

  .check input {
    height: auto;
    accent-color: var(--primary);
  }

  .error {
    margin: 0;
  }
</style>
