<script>
  import { api, errText } from './api.js'

  let { onCreated, onCancel } = $props()

  let name = $state('')
  let description = $state('')
  let kind = $state('2d')
  let error = $state('')
  let creating = $state(false)

  async function create() {
    if (!name.trim() || creating) return
    error = ''
    creating = true
    try {
      await api().NewGame(name, description, kind)
      onCreated()
    } catch (e) {
      error = errText(e)
    } finally {
      creating = false
    }
  }
</script>

<div class="page">
  <section class="box">
    <div class="line">
      <input bind:value={name} placeholder="Game name" aria-label="Game name" {@attach (el) => el.focus()} />
      <select bind:value={kind} aria-label="2D or 3D">
        <option value="2d">2D</option>
        <option value="3d">3D</option>
      </select>
    </div>

    <textarea bind:value={description} rows="8" placeholder="Description" aria-label="Description"></textarea>

    {#if error}<p class="error">{error}</p>{/if}

    <div class="row">
      <button class="btn primary go" onclick={create} disabled={creating || !name.trim()}>{creating ? 'Creating...' : 'Create'}</button>
      <button class="btn go" onclick={onCancel} disabled={creating}>Cancel</button>
    </div>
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

  .line {
    display: flex;
    gap: 2px;
  }

  .line input {
    flex: 1;
    min-width: 0;
  }

  .line select {
    flex: none;
    padding: 0 12px;
  }

  /* long text wraps and scrolls down, never sideways */
  textarea {
    width: 100%;
    resize: vertical;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    overflow-x: hidden;
    overflow-y: auto;
  }

  .error {
    margin: 0;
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
