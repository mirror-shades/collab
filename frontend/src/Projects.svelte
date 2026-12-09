<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'

  let { onOpen, onSetup } = $props()

  let lib = $state({ games: [], joined: false, server: '', problem: '' })
  let devDir = $state('')
  let loaded = $state(false)
  let error = $state('')
  let busy = $state('') // '' | create | the cloneUrl being downloaded

  let creating = $state(false)
  let gameName = $state('')

  onMount(load)

  async function load() {
    try {
      lib = await api().Projects()
      devDir = (await api().GetSetup()).devDir
    } catch (e) {
      error = errText(e)
    }
    loaded = true
  }

  async function run(kind, fn) {
    error = ''
    busy = kind
    try {
      await fn()
    } catch (e) {
      error = errText(e)
    } finally {
      busy = ''
    }
  }

  // a downloaded game opens; one not downloaded yet downloads first
  const open = (p) =>
    run(p.dir ? '' : p.cloneUrl, async () => {
      if (p.dir) await api().OpenProject(p.dir)
      else await api().Download(p.cloneUrl)
      onOpen()
    })

  const create = () =>
    run('create', async () => {
      await api().NewGame(gameName)
      onOpen()
    })

</script>

<div class="page">
  <section class="box">
    <h1>Projects</h1>
    <p class="sub">Every game on the studio server ({lib.server})</p>

    <div class="list">
      {#each lib.games as p (p.dir || p.cloneUrl)}
        <button
          class="project"
          class:remote={!p.dir}
          onclick={() => open(p)}
          disabled={!!busy}
          title={p.dir || 'Download into ' + devDir}
        >
          <span class="name">{p.name}</span>
          {#if p.description && p.description !== p.name}<span class="desc">{p.description}</span>{/if}
          <span class="where">
            {#if busy && busy === p.cloneUrl && !p.dir}
              Downloading...
            {:else if !p.dir}
              Not downloaded yet · click to download
            {/if}
          </span>
        </button>
      {/each}
      <button class="project add" onclick={() => (creating = !creating)}>+ Start a new game</button>
    </div>

    {#if lib.problem}<p class="hint">{lib.problem}</p>{/if}

    {#if loaded && lib.games.length === 0 && !creating && !lib.problem}
      <p class="hint">No games on the studio server yet. Start the first one.</p>
    {/if}

    {#if creating}
      <div class="join">
        <input
          bind:value={gameName}
          placeholder="Name of the game"
          {@attach (el) => el.focus()}
          onkeydown={(e) => e.key === 'Enter' && gameName.trim() && create()}
        />
        <button onclick={create} disabled={!!busy || !gameName.trim()}>{busy === 'create' ? 'Creating...' : 'Create'}</button>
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

  .project {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .project:hover:not(:disabled) {
    border-color: var(--line-hi);
  }

  .project:disabled {
    cursor: default;
  }

  .project.remote {
    border-style: dashed;
  }

  .desc,
  .where {
    color: var(--dim);
    font-size: 12px;
  }

  .where:empty {
    display: none;
  }

  .sub {
    margin: -20px 0 24px;
    text-align: center;
    color: var(--dim);
    font-size: 13px;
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
