<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'
  import GameHeader from './GameHeader.svelte'

  let { library, refreshing = false, onRefresh, onOpen, onNew, onAdd } = $props()

  let lib = $derived(library)
  let showArchived = $state(false)
  let devDir = $state('')
  let loaded = $state(false)
  let error = $state('')
  let busy = $state('') // '' | the cloneUrl being downloaded

  onMount(load)

  async function load() {
    try {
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

  const restore = (p) =>
    run('restore:' + p.cloneUrl, async () => {
      await api().RestoreGame(p.cloneUrl)
      await onRefresh()
    })

  // a downloaded game opens; one not downloaded yet downloads first
  const open = (p) =>
    run(p.dir ? '' : p.cloneUrl, async () => {
      if (p.dir) await api().OpenProject(p.dir)
      else await api().Download(p.cloneUrl)
      onOpen()
    })

</script>

<div class="screen">
  <GameHeader active={refreshing || !!busy}>
    <div class="actions">
      <button class="btn" onclick={onAdd} title="Bring in a Godot game you already have">Add a game</button>
      <button class="btn primary" onclick={onNew}>
        <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4v16M4 12h16" stroke="currentColor" stroke-width="2" /></svg>
        New game
      </button>
    </div>
  </GameHeader>

  <section class="list">
    <div class="scroll">
      {#each lib.games as p (p.dir || p.cloneUrl)}
        <button
          class="game"
          onclick={() => open(p)}
          disabled={!!busy}
          title={p.dir || 'Download into ' + devDir}
        >
          <span class="text">
            <span class="name">{p.name}</span>
            {#if p.description && p.description !== p.name}<span class="desc">{p.description}</span>{/if}
          </span>
          {#if p.update}<span class="update-flag" aria-label="An update is available">Update available</span>{/if}
          {#if !p.dir}<span class="where">Not on this PC</span>{/if}
          <span class="action">{busy && busy === p.cloneUrl && !p.dir ? 'Downloading...' : p.dir ? 'Open' : 'Download'}</span>
        </button>
      {:else}
        {#if loaded && !refreshing && !lib.problem}<p class="empty">No games yet</p>{/if}
      {/each}

      {#if lib.problem}<p class="hint">{lib.problem}</p>{/if}
      {#if error}<p class="error">{error}</p>{/if}

      {#if lib.archived?.length}
        <button class="archived-toggle" onclick={() => (showArchived = !showArchived)} aria-expanded={showArchived}>
          <svg width="12" height="12" viewBox="0 0 24 24" aria-hidden="true" class:open={showArchived}><path d="M9 6l6 6-6 6" fill="none" stroke="currentColor" stroke-width="2" /></svg>
          Archived games ({lib.archived.length})
        </button>
        {#if showArchived}
          {#each lib.archived as p (p.dir || p.cloneUrl)}
            <div class="game archived">
              <span class="text">
                <span class="name">{p.name}</span>
                {#if p.description && p.description !== p.name}<span class="desc">{p.description}</span>{/if}
              </span>
              <button class="action" onclick={() => restore(p)} disabled={!!busy}>
                {busy === 'restore:' + p.cloneUrl ? 'Restoring...' : 'Restore'}
              </button>
            </div>
          {/each}
        {/if}
      {/if}
    </div>
  </section>
</div>

<style>
  .screen {
    height: 100vh;
    height: 100dvh;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .actions {
    display: flex;
    margin-left: auto;
    gap: 2px;
  }

  /* The padding lives on the outer frame, so the scrollbar only spans the
     content area and stays clear of the top and bottom gaps. */
  .list {
    flex: 1;
    min-height: 0;
    width: min(880px, 100% - 48px);
    margin: 0 auto;
    padding: 48px 0;
    display: flex;
    flex-direction: column;
  }

  .scroll {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
    overflow-y: auto;
    scrollbar-gutter: stable;
  }

  .game {
    min-height: 76px;
    padding: 16px 24px;
    display: flex;
    align-items: center;
    gap: 24px;
    text-align: left;
    background: var(--raised);
  }

  .game:hover:not(:disabled) {
    background: var(--raised-hi);
  }

  .game:disabled {
    opacity: 1;
  }

  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .name {
    font-size: 16px;
    font-weight: 600;
  }

  .desc {
    font-size: 14px;
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .where {
    flex: none;
    font-size: 13px;
    color: var(--dim);
  }

  .update-flag {
    flex: none;
    padding: 5px 9px;
    color: #21160d;
    background: #e88932;
    font-size: 12px;
    font-weight: 700;
  }

  .action {
    flex: none;
    min-width: 96px;
    height: 36px;
    padding: 0 14px;
    display: grid;
    place-items: center;
    background: var(--raised-hi);
    font-size: 14px;
    font-weight: 600;
  }

  .archived-toggle {
    align-self: flex-start;
    display: flex;
    align-items: center;
    gap: 8px;
    height: 36px;
    margin-top: 32px;
    padding: 0 8px;
    margin-left: -8px;
    font-size: 14px;
    color: var(--dim);
  }

  .archived-toggle:hover {
    color: var(--text);
  }

  .archived-toggle svg {
    transition: transform 0.12s;
  }

  .archived-toggle svg.open {
    transform: rotate(90deg);
  }

  .game.archived {
    background: var(--sunk);
  }

  .game.archived .name {
    color: var(--muted);
  }

  .action:hover:not(:disabled) {
    background: var(--primary);
  }

  .empty,
  .hint {
    color: var(--dim);
    font-size: 14px;
  }

  .empty {
    text-align: center;
  }
</style>
