<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'

  let { onOpen, onSetup } = $props()

  let projects = $state([])
  let devDir = $state('')
  let loaded = $state(false)
  let error = $state('')

  let joining = $state(false)
  let invite = $state('')
  let name = $state('')
  let busy = $state(false)

  onMount(async () => {
    try {
      projects = await api().Projects()
      devDir = (await api().GetSetup()).devDir
      name = (await api().Status()).me
    } catch (e) {
      error = errText(e)
    }
    loaded = true
  })

  async function open(p) {
    try {
      await api().OpenProject(p.dir)
      onOpen()
    } catch (e) {
      error = errText(e)
    }
  }

  async function join() {
    error = ''
    busy = true
    try {
      await api().JoinProject(invite, name)
      onOpen()
    } catch (e) {
      error = errText(e)
    } finally {
      busy = false
    }
  }
</script>

<div class="page">
  <section class="box">
    <h1>Projects</h1>

    <div class="list">
      {#each projects as p (p.dir)}
        <button class="project" onclick={() => open(p)} title={p.dir}>{p.name}</button>
      {/each}
      <button class="project add" onclick={() => (joining = !joining)}>+ Join with invite</button>
    </div>

    {#if loaded && projects.length === 0 && !joining}
      <p class="hint">No games in {devDir} yet. Join one with the invite link you were sent.</p>
    {/if}

    {#if joining}
      <div class="join">
        <input bind:value={invite} placeholder="Invite link" />
        <input bind:value={name} placeholder="Your name" class="name" />
        <button onclick={join} disabled={busy || !invite.trim()}>{busy ? 'Joining...' : 'Join'}</button>
      </div>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}

    <button class="link" onclick={onSetup}>Setup</button>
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
    position: relative;
    width: min(960px, 100%);
    padding: 40px 64px 48px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 48px;
  }

  h1 {
    margin: 0 0 28px;
    text-align: center;
    font-size: 24px;
    font-weight: 500;
  }

  .list {
    display: flex;
    flex-wrap: wrap;
    gap: 20px;
  }

  .project {
    width: 200px;
    padding: 18px 20px;
    text-align: left;
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: 14px;
    font-size: 16px;
  }

  .project:hover {
    border-color: var(--line-hi);
  }

  .add {
    color: var(--dim);
    border-style: dashed;
  }

  .hint {
    margin-top: 20px;
    color: var(--dim);
    font-size: 14px;
  }

  .join {
    display: flex;
    gap: 8px;
    margin-top: 20px;
  }

  .join input {
    flex: 1;
    min-width: 0;
  }

  .join .name {
    flex: 0 0 160px;
  }

  .join button {
    padding: 0 18px;
    background: var(--accent);
    border: none;
    border-radius: 8px;
    color: white;
  }

  .join button:disabled {
    opacity: 0.6;
  }

  .error {
    color: #ff8a8a;
    font-size: 14px;
  }

  .link {
    position: absolute;
    top: 24px;
    right: 40px;
    background: none;
    border: none;
    color: var(--dim);
    font-size: 13px;
  }

  .link:hover {
    color: var(--text);
  }
</style>
