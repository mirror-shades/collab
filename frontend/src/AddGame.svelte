<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'

  let { onAdded, onCancel } = $props()

  let game = $state(null) // what LookAtGame found, once a folder is chosen
  let name = $state('')
  let description = $state('')
  let leave = $state([]) // top-level folders to leave behind
  let looking = $state(false)
  let adding = $state(false)
  let progress = $state('')
  let error = $state('')

  // AddGame says what it is doing while it copies and uploads
  onMount(() => window.runtime?.EventsOn?.('addgame:progress', (line) => (progress = line)))

  async function choose() {
    error = ''
    try {
      const dir = await api().ChooseGameFolder()
      if (!dir) return
      looking = true
      const g = await api().LookAtGame(dir)
      game = g
      name = g.name
      description = g.description
      leave = []
    } catch (e) {
      error = errText(e)
    } finally {
      looking = false
    }
  }

  async function add() {
    if (!game || !name.trim() || adding) return
    error = ''
    progress = ''
    adding = true
    try {
      await api().AddGame(game.dir, name, description, leave)
      onAdded()
    } catch (e) {
      error = errText(e)
    } finally {
      adding = false
    }
  }

  function toggle(path) {
    leave = leave.includes(path) ? leave.filter((p) => p !== path) : [...leave, path]
  }

  // what goes up: the whole game, less the folders left out
  const skipped = $derived(game ? game.folders.filter((f) => leave.includes(f.path)) : [])
  const upload = $derived(game ? game.bytes - skipped.reduce((n, f) => n + f.bytes, 0) : 0)
  const count = $derived(game ? game.files - skipped.reduce((n, f) => n + f.files, 0) : 0)

  function size(n) {
    if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + ' GB'
    if (n >= 1 << 20) return Math.round(n / (1 << 20)) + ' MB'
    if (n >= 1 << 10) return Math.round(n / (1 << 10)) + ' KB'
    return n + ' bytes'
  }
</script>

<div class="page">
  <section class="box">
    {#if !game}
      <p class="lead">
        Bring in a Godot game you already have. collab puts a copy in your games folder and uploads it to the studio, where
        everyone can work on it. The original folder stays exactly as it is.
      </p>
      {#if error}<p class="error">{error}</p>{/if}
      <div class="row">
        <button class="btn primary go" onclick={choose} disabled={looking}>{looking ? 'Looking...' : 'Choose its folder'}</button>
        <button class="btn go" onclick={onCancel} disabled={looking}>Cancel</button>
      </div>
      <p class="hint">The folder with project.godot in it.</p>
    {:else}
      <input bind:value={name} placeholder="Game name" aria-label="Game name" disabled={adding} />
      <textarea bind:value={description} rows="4" placeholder="Description" aria-label="Description" disabled={adding}></textarea>

      <div class="facts">
        <p class="from" title={game.dir}>{game.dir}</p>
        <p>Uploads {size(upload)} ({count.toLocaleString()} files).</p>

        {#if game.folders.length}
          <p class="label">Biggest folders: untick any that don't belong in the game (screenshots, test output)</p>
          {#each game.folders as f (f.path)}
            <label class="check">
              <input type="checkbox" checked={!leave.includes(f.path)} onchange={() => toggle(f.path)} disabled={adding} />
              <span class="path">{f.path}</span>
              <span class="dim">{size(f.bytes)}</span>
            </label>
          {/each}
        {/if}

        {#if game.left.length}
          <p class="label">Stays on this computer (the game ignores it)</p>
          {#each game.left as f (f.path)}
            <p class="kept"><span class="path">{f.path}</span> <span class="dim">{size(f.bytes)}</span></p>
          {/each}
        {/if}
      </div>

      {#if error}<p class="error">{error}</p>{/if}
      {#if adding && progress}<p class="hint">{progress}</p>{/if}

      <div class="row">
        <button class="btn primary go" onclick={add} disabled={adding || !name.trim()}>{adding ? 'Adding...' : 'Add to the studio'}</button>
        <button class="btn go" onclick={choose} disabled={adding || looking}>Another folder</button>
        <button class="btn go" onclick={onCancel} disabled={adding}>Cancel</button>
      </div>
    {/if}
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
    width: min(560px, 100%);
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .lead {
    margin: 0 0 8px;
    line-height: 1.5;
  }

  textarea {
    width: 100%;
    resize: vertical;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    overflow-x: hidden;
    overflow-y: auto;
  }

  .facts {
    padding: 16px;
    background: var(--raised);
    display: flex;
    flex-direction: column;
    gap: 8px;
    font-size: 14px;
  }

  .facts p {
    margin: 0;
  }

  .from {
    color: var(--dim);
    font-size: 13px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .label {
    margin-top: 8px !important;
    color: var(--muted);
  }

  .check {
    display: flex;
    gap: 10px;
    align-items: center;
  }

  .check input {
    height: auto;
    accent-color: var(--primary);
  }

  .path {
    font-family: ui-monospace, Consolas, monospace;
    font-size: 13px;
  }

  .dim {
    color: var(--dim);
    font-size: 13px;
  }

  .error,
  .hint {
    margin: 0;
  }

  .hint {
    color: var(--dim);
    font-size: 14px;
  }

  .row {
    display: flex;
    gap: 2px;
    margin-top: 8px;
  }

  .go {
    height: 48px;
    padding: 0 28px;
    font-size: 15px;
  }
</style>
