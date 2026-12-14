<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'
  import Join from './Join.svelte'
  import Setup from './Setup.svelte'
  import Projects from './Projects.svelte'
  import NewGame from './NewGame.svelte'
  import AddGame from './AddGame.svelte'
  import Project from './Project.svelte'
  import Profile from './Profile.svelte'

  // screens: loading, join, setup, projects, newgame, addgame, project. Joining comes first:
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
  // The game list and its update flags stay alive while screens change.
  const emptyLibrary = { games: [], archived: [], joined: false, server: '', problem: '' }
  let projectLibrary = $state(loadCachedLibrary())
  let libraryTimer = 0
  let libraryRefreshing = $state(false)

  function loadCachedLibrary() {
    try {
      const cached = JSON.parse(localStorage.getItem('collab-project-library') || 'null')
      if (cached && Array.isArray(cached.games) && Array.isArray(cached.archived)) return cached
    } catch {}
    return emptyLibrary
  }

  async function refreshProjectLibrary() {
    if (libraryRefreshing) return
    libraryRefreshing = true
    try {
      projectLibrary = await api().Projects()
      localStorage.setItem('collab-project-library', JSON.stringify(projectLibrary))
    } catch (e) {
      projectLibrary = { ...projectLibrary, problem: errText(e) }
    } finally {
      libraryRefreshing = false
    }
  }

  function startProjectLibraryPolling() {
    refreshProjectLibrary()
    if (!libraryTimer) libraryTimer = setInterval(refreshProjectLibrary, 60_000)
  }

  // a newer release, found on start; the corner card offers to install it
  let version = $state('')
  let newer = $state('')
  let updating = $state(false)
  let updateError = $state('')
  let updateHidden = $state(false)

  async function checkForUpdate() {
    try {
      const u = await api().CheckForUpdate()
      version = u.current
      newer = u.available
    } catch (e) {
      console.warn(errText(e)) // offline, or GitHub is down: try next start
    }
  }

  async function installUpdate() {
    updating = true
    updateError = ''
    try {
      await api().InstallUpdate() // on success collab restarts as the new version
    } catch (e) {
      updateError = errText(e)
      updating = false
    }
  }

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

  // Setup is reachable from the menu once you have joined
  const canSetup = $derived(['projects', 'project', 'newgame', 'addgame', 'profile'].includes(screen))

  function openSetup() {
    closeMenu()
    screen = 'setup'
  }

  // the profile goes back to wherever it was opened from
  let beforeProfile = $state('projects')
  function openProfile() {
    closeMenu()
    if (screen !== 'profile') beforeProfile = screen
    screen = 'profile'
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
    checkForUpdate()
    const s = await api().GetSetup()
    // a code entered on an earlier run that setup never redeemed
    if (!s.joined && s.invite) inviteCode = s.invite
    screen = !s.joined ? (inviteCode ? 'setup' : 'join') : s.configured ? 'projects' : 'setup'
    if (s.joined && s.configured) startProjectLibraryPolling()
  })

  $effect(() => () => {
    if (libraryTimer) clearInterval(libraryTimer)
  })
</script>

{#if api()}
  <div class="settings">
    <button class="menu-btn" title="Menu" aria-label="Menu" aria-expanded={menu} onclick={() => (menu ? closeMenu() : (menu = true))}>
      <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
        <path d="M4 7h16M4 12h16M4 17h16" stroke="currentColor" stroke-width="1.8" />
      </svg>
    </button>

    {#if menu}
      <div class="menu">
        {#if !confirming}
          {#if canSetup}<button class="item" onclick={openProfile}>Profile</button>{/if}
          {#if canSetup}<button class="item" onclick={openSetup}>Setup</button>{/if}
          <button class="item" onclick={() => (confirming = true)}>Reset app data...</button>
          {#if version}<p class="version">collab {version}</p>{/if}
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

{#if newer && !updateHidden}
  <div class="update" role="status">
    <p><strong>collab {newer}</strong> is out. Updating restarts collab.</p>
    {#if updateError}
      <p class="error">{updateError}</p>
    {/if}
    <div class="update-row">
      {#if updateError}
        <button class="btn" onclick={() => api().OpenUpdatePage()}>Download page</button>
      {:else}
        <button class="btn" onclick={() => (updateHidden = true)} disabled={updating}>Later</button>
      {/if}
      <button class="btn primary" onclick={installUpdate} disabled={updating}>
        {updating ? 'Updating...' : updateError ? 'Try again' : 'Update'}
      </button>
    </div>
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
    onDone={() => ((inviteCode = ''), (screen = 'projects'), startProjectLibraryPolling())}
  />
{:else if screen === 'projects'}
  <Projects library={projectLibrary} refreshing={libraryRefreshing} onRefresh={refreshProjectLibrary} onOpen={() => (screen = 'project')} onNew={() => (screen = 'newgame')} onAdd={() => (screen = 'addgame')} />
{:else if screen === 'newgame'}
  <NewGame onCreated={() => (refreshProjectLibrary(), (screen = 'project'))} onCancel={() => (screen = 'projects')} />
{:else if screen === 'addgame'}
  <AddGame onAdded={() => (refreshProjectLibrary(), (screen = 'project'))} onCancel={() => (screen = 'projects')} />
{:else if screen === 'project'}
  <Project refreshing={libraryRefreshing} onBack={() => (screen = 'projects')} />
{:else if screen === 'profile'}
  <Profile onBack={() => (screen = beforeProfile)} />
{/if}
{/key}

<style>
  /* Tide: one dark blue-green ground, flat panels a shade lighter or darker,
     off-white text, and one teal for the main action on each screen. */
  :global(*) {
    box-sizing: border-box;
  }

  :global(body) {
    margin: 0;
    background: var(--bg);
    color: var(--text);
    font-family: Inter, 'Segoe UI', system-ui, sans-serif;
    font-size: 15px;
    -webkit-font-smoothing: antialiased;
    color-scheme: dark;
    --bg: #0f2b2a;
    --sunk: #0c2221;
    --raised: #223c3b;
    --raised-hi: #314948;
    --line: #27403f;
    --text: #f3f8f6;
    --soft: #dce8e4;
    --muted: #c3d6d0;
    --dim: #a9c4bd;
    --primary: #23725f;
    --primary-hi: #2a806b;
    --mint: #9fe3cf;
    --warn: #f2be9a;
    --warn-line: #e8a87c;
    --mono: 'Cascadia Mono', Consolas, monospace;
    /* older names some components still use */
    --card: var(--raised);
    --panel: var(--raised);
  }

  :global(button) {
    font: inherit;
    color: inherit;
    cursor: pointer;
    border: 0;
    border-radius: 0;
    background: none;
  }

  :global(button:disabled) {
    cursor: default;
    opacity: 0.55;
  }

  :global(button:focus-visible),
  :global(a:focus-visible) {
    outline: 2px solid var(--mint);
    outline-offset: 2px;
  }

  :global(input),
  :global(select),
  :global(textarea) {
    font: inherit;
    color: var(--text);
    background: var(--sunk);
    border: 1px solid var(--line);
    border-radius: 0;
    padding: 0 14px;
    height: 44px;
  }

  :global(textarea) {
    height: auto;
    padding: 12px 14px;
    line-height: 1.5;
  }

  :global(input::placeholder),
  :global(textarea::placeholder) {
    color: var(--dim);
  }

  :global(input:focus),
  :global(select:focus),
  :global(textarea:focus) {
    outline: none;
    border-color: var(--dim);
  }

  /* shared buttons: .btn is a quiet panel, .btn.primary the one main action */
  :global(.btn) {
    height: 40px;
    padding: 0 18px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 10px;
    background: var(--raised);
    font-size: 14px;
    font-weight: 600;
    white-space: nowrap;
  }

  :global(.btn:hover:not(:disabled)) {
    background: var(--raised-hi);
  }

  :global(.btn.primary) {
    background: var(--primary);
  }

  :global(.btn.primary:hover:not(:disabled)) {
    background: var(--primary-hi);
  }

  :global(.error) {
    color: var(--warn);
    font-size: 14px;
  }

  /* sits in the right end of each screen's 64px top bar */
  .settings {
    position: fixed;
    top: 12px;
    right: 16px;
    z-index: 100;
  }

  .menu-btn {
    display: grid;
    place-items: center;
    width: 40px;
    height: 40px;
    margin-left: auto;
    color: var(--dim);
  }

  .menu-btn:hover,
  .menu-btn[aria-expanded='true'] {
    color: var(--text);
    background: var(--raised);
  }

  .menu {
    position: absolute;
    top: 44px;
    right: 0;
    width: 280px;
    padding: 4px;
    background: var(--raised);
    box-shadow: 0 12px 32px rgb(0 0 0 / 0.35);
  }

  .menu p {
    margin: 8px 10px 12px;
    font-size: 13px;
    line-height: 1.5;
    color: var(--muted);
  }

  .item {
    width: 100%;
    height: 40px;
    padding: 0 12px;
    text-align: left;
    font-size: 14px;
  }

  .item:hover {
    background: var(--raised-hi);
  }

  .row {
    display: flex;
    justify-content: flex-end;
    gap: 4px;
    padding: 0 6px 6px;
  }

  .row button {
    height: 36px;
    padding: 0 14px;
    background: var(--raised-hi);
    font-size: 14px;
  }

  .row .danger {
    background: #8a3a2e;
  }

  .menu .version {
    margin: 6px 12px 6px;
    font-size: 12px;
    color: var(--dim);
  }

  /* the update offer, out of the way in the bottom right corner */
  .update {
    position: fixed;
    right: 16px;
    bottom: 16px;
    z-index: 90;
    width: 320px;
    padding: 14px 16px;
    background: var(--raised);
    box-shadow: 0 12px 32px rgb(0 0 0 / 0.35);
  }

  .update p {
    margin: 0 0 12px;
    font-size: 14px;
    line-height: 1.5;
    color: var(--soft);
  }

  .update strong {
    color: var(--text);
  }

  .update-row {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
  }

  .update-row .btn {
    height: 36px;
    padding: 0 14px;
  }

  .update-row .btn:not(.primary) {
    background: var(--raised-hi);
  }

  .center {
    margin-top: 40vh;
    text-align: center;
    color: var(--dim);
  }
</style>
