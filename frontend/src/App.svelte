<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'
  import Join from './Join.svelte'
  import Setup from './Setup.svelte'
  import Projects from './Projects.svelte'
  import NewGame from './NewGame.svelte'
  import Project from './Project.svelte'

  // screens: loading, join, setup, projects, newgame, project. Joining comes first:
  // without an account on the studio server nothing else works.
  let screen = $state('loading')
  let error = $state('')

  // the invite code, carried from the code screen to Setup, which redeems
  // it with your name; inviteError is why the server refused it
  let inviteCode = $state('')
  let inviteError = $state('')

  // the settings menu in the top right corner
  let menu = $state(false)
  let confirming = $state(false)
  let resetting = $state(false)
  let resetError = $state('')
  // bumped by a reset so every screen starts over
  let generation = $state(0)

  function closeMenu() {
    menu = false
    confirming = false
    resetError = ''
  }

  async function reset() {
    resetting = true
    resetError = ''
    try {
      await api().ResetData()
      closeMenu()
      inviteCode = ''
      inviteError = ''
      screen = 'join'
      generation++
    } catch (e) {
      resetError = errText(e)
    } finally {
      resetting = false
    }
  }

  function enterInvite(code) {
    inviteCode = code
    inviteError = ''
    screen = 'setup'
    // remembered until setup redeems it; losing it only means typing it again
    api().SaveInvite(code).catch((e) => console.warn(errText(e)))
  }

  function badInvite(msg) {
    inviteError = msg
    screen = 'join'
    api().SaveInvite('').catch((e) => console.warn(errText(e)))
  }

  onMount(async () => {
    if (!api()) {
      error = 'Open this window through the collab app.'
      return
    }
    const s = await api().GetSetup()
    // a code entered on an earlier run that setup never redeemed
    if (!s.joined && s.invite) inviteCode = s.invite
    screen = !s.joined ? (inviteCode ? 'setup' : 'join') : s.configured ? 'projects' : 'setup'
  })
</script>

{#if api()}
  <div class="settings">
    <button class="gear" title="Settings" aria-label="Settings" onclick={() => (menu ? closeMenu() : (menu = true))}>
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
        <circle cx="12" cy="12" r="3" />
        <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1.08-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1.08 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
      </svg>
    </button>

    {#if menu}
      <div class="menu">
        {#if !confirming}
          <button class="item" onclick={() => (confirming = true)}>Reset app data...</button>
        {:else}
          <p>
            Forget your studio account, name, folders and saved login on this computer, as if the app were new?
            You will need an invite again. Your game folders stay, and nothing on the server changes.
          </p>
          <div class="row">
            <button onclick={closeMenu} disabled={resetting}>Cancel</button>
            <button class="danger" onclick={reset} disabled={resetting}>{resetting ? 'Resetting...' : 'Reset'}</button>
          </div>
          {#if resetError}<p class="error">{resetError}</p>{/if}
        {/if}
      </div>
    {/if}
  </div>
{/if}

{#key generation}
{#if error}
  <p class="center">{error}</p>
{:else if screen === 'join'}
  <Join code={inviteCode} error={inviteError} onDone={enterInvite} />
{:else if screen === 'setup'}
  <Setup
    invite={inviteCode}
    onBadInvite={badInvite}
    onDone={() => ((inviteCode = ''), (screen = 'projects'))}
  />
{:else if screen === 'projects'}
  <Projects onOpen={() => (screen = 'project')} onSetup={() => (screen = 'setup')} onNew={() => (screen = 'newgame')} />
{:else if screen === 'newgame'}
  <NewGame onCreated={() => (screen = 'project')} onCancel={() => (screen = 'projects')} />
{:else if screen === 'project'}
  <Project onBack={() => (screen = 'projects')} onSetup={() => (screen = 'setup')} />
{/if}
{/key}

<style>
  :global(*) {
    box-sizing: border-box;
  }

  :global(body) {
    margin: 0;
    background: var(--bg);
    color: var(--text);
    font-family: 'Segoe UI', system-ui, sans-serif;
    color-scheme: dark;
    --bg: #141418;
    --panel: #1b1b22;
    --card: #202029;
    --line: #30303c;
    --line-hi: #4a4a5a;
    --text: #e8e8ee;
    --dim: #8b8b98;
    --accent: #2b5cff;
    --pick: #3a3424;
    --pick-line: #d9b95c;
  }

  :global(button) {
    font: inherit;
    color: inherit;
    cursor: pointer;
  }

  :global(input),
  :global(select),
  :global(textarea) {
    font: inherit;
    color: var(--text);
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: 8px;
    padding: 10px 12px;
  }

  :global(input:focus),
  :global(select:focus),
  :global(textarea:focus) {
    outline: none;
    border-color: var(--line-hi);
  }

  .settings {
    position: fixed;
    top: 10px;
    right: 10px;
    z-index: 100;
  }

  .gear {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    margin-left: auto;
    background: none;
    border: 1px solid transparent;
    border-radius: 8px;
    color: var(--dim);
  }

  .gear:hover {
    color: var(--text);
    border-color: var(--line);
    background: var(--card);
  }

  .menu {
    position: absolute;
    top: 38px;
    right: 0;
    width: 280px;
    padding: 6px;
    background: var(--panel);
    border: 1px solid var(--line-hi);
    border-radius: 10px;
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.4);
  }

  .menu p {
    margin: 6px 8px 10px;
    font-size: 13px;
    line-height: 1.4;
    color: var(--dim);
  }

  .item {
    width: 100%;
    padding: 8px 10px;
    text-align: left;
    background: none;
    border: none;
    border-radius: 6px;
  }

  .item:hover {
    background: var(--card);
  }

  .row {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    padding: 0 4px 4px;
  }

  .row button {
    padding: 6px 12px;
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: 6px;
  }

  .row .danger {
    background: #8a2330;
    border-color: #a8303f;
  }

  .menu .error {
    color: #ff8a8a;
  }

  .center {
    margin-top: 40vh;
    text-align: center;
    color: var(--dim);
  }
</style>
