<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'

  // onSaved: the name or description changed; onArchived: the game is gone
  // from the list, so the screen should go back to it.
  let { onClose, onSaved, onArchived } = $props()

  let current = $state(null) // what the server has
  let name = $state('')
  let description = $state('')
  let error = $state('')
  let done = $state('')
  let busy = $state('') // '' | load | save | archive
  let confirming = $state(false)

  onMount(async () => {
    busy = 'load'
    try {
      current = await api().GameSettings()
      name = current.name
      description = current.description
    } catch (e) {
      error = errText(e)
    } finally {
      busy = ''
    }
  })

  // the repository's name on the server, as the app makes it (folderName in actions.go)
  const repoName = (s) =>
    s
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '_')
      .replace(/^_+|_+$/g, '')

  const tidy = (s) => s.trim().replace(/\s+/g, ' ')
  const changed = $derived(current && (tidy(name) !== current.name || tidy(description) !== current.description))
  const newRepo = $derived(repoName(name))
  const renamesRepo = $derived(current && newRepo && newRepo !== current.repo)

  async function save() {
    if (!changed || busy) return
    error = ''
    busy = 'save'
    try {
      done = await api().SaveGameSettings(name, description)
      onSaved?.()
    } catch (e) {
      error = errText(e)
    } finally {
      busy = ''
    }
  }

  async function archive() {
    if (busy) return
    error = ''
    busy = 'archive'
    try {
      await api().ArchiveGame()
      onArchived?.()
    } catch (e) {
      error = errText(e)
      confirming = false
    } finally {
      busy = ''
    }
  }

  const close = () => !busy && onClose()
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && close()} />

<!-- the backdrop closes on a click outside, but not while saving -->
<div class="backdrop" role="presentation" onclick={(e) => e.target === e.currentTarget && close()}>
  <div class="dialog" role="dialog" aria-modal="true" aria-labelledby="settings-heading">
    <h2 id="settings-heading">{done ? 'Saved' : 'Game settings'}</h2>

    {#if done}
      <p class="note">{done}</p>
      <div class="row">
        <button class="btn primary big" onclick={onClose} {@attach (el) => el.focus()}>Done</button>
      </div>
    {:else if !current}
      {#if error}<p class="note error">{error}</p>{:else}<p class="note">Loading...</p>{/if}
      <div class="row">
        <button class="btn big" onclick={onClose}>Close</button>
      </div>
    {:else}
      {#if current.offline}
        <p class="note error">Can't reach the studio server, so the settings can't be changed right now.</p>
      {/if}

      <label>
        <span>Name</span>
        <input bind:value={name} maxlength="80" disabled={current.offline} {@attach (el) => el.focus()}
          onkeydown={(e) => e.key === 'Enter' && save()} />
      </label>
      <label>
        <span>Description</span>
        <input bind:value={description} maxlength="255" placeholder="What the game is, in a sentence" disabled={current.offline}
          onkeydown={(e) => e.key === 'Enter' && save()} />
      </label>

      <p class="note small">
        {#if renamesRepo}
          Renames it for everyone, and on the server from <code>{current.repo}</code> to <code>{newRepo}</code>.
          Everyone's copy follows the next time they open collab; folders keep their names.
        {:else}
          Changes are saved for everyone on the studio server.
        {/if}
      </p>

      {#if error}<p class="note error">{error}</p>{/if}

      <div class="row">
        <button class="btn primary big" onclick={save} disabled={!!busy || !changed || !tidy(name) || current.offline}>
          {busy === 'save' ? 'Saving...' : 'Save'}
        </button>
        <button class="btn big" onclick={onClose} disabled={!!busy}>Cancel</button>
      </div>

      <div class="archive">
        {#if confirming}
          <p class="note">
            Archive {current.name}? It leaves the games list for everyone, and anyone can bring it back from Archived games.
            Copies on computers stay where they are.
          </p>
          <div class="row">
            <button class="btn big danger" onclick={archive} disabled={!!busy}>{busy === 'archive' ? 'Archiving...' : 'Archive'}</button>
            <button class="btn big" onclick={() => (confirming = false)} disabled={!!busy}>Keep it</button>
          </div>
        {:else}
          <div class="archive-line">
            <span class="note small">Done with this game? Archiving takes it off everyone's games list.</span>
            <button class="btn" onclick={() => (confirming = true)} disabled={!!busy || current.offline}>Archive...</button>
          </div>
        {/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    padding: 24px;
    background: rgb(0 0 0 / 0.55);
  }

  .dialog {
    display: flex;
    flex-direction: column;
    gap: 14px;
    width: 100%;
    max-width: 560px;
    padding: 28px 32px 32px;
    background: var(--bg);
    border: 1px solid var(--line);
    box-shadow: 0 16px 48px rgb(0 0 0 / 0.4);
  }

  h2 {
    margin: 0 0 4px;
    font-size: 20px;
    font-weight: 700;
  }

  label {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  label span {
    font-size: 13px;
    font-weight: 600;
    color: var(--muted);
  }

  .note {
    margin: 0;
    font-size: 14px;
    line-height: 1.5;
    color: var(--soft);
  }

  .note.small {
    font-size: 13px;
    color: var(--dim);
  }

  .note.error {
    color: var(--warn);
  }

  code {
    font-family: var(--mono);
    font-size: 12px;
    color: var(--muted);
  }

  .row {
    display: flex;
    gap: 2px;
  }

  .archive {
    display: flex;
    flex-direction: column;
    gap: 12px;
    margin-top: 12px;
    padding-top: 20px;
    border-top: 1px solid var(--line);
  }

  .archive-line {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
  }

  .danger {
    background: #8a3a2e;
  }

  .danger:hover:not(:disabled) {
    background: #9c4536;
  }
</style>
