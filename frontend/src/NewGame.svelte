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
    <div class="fields">
      <div class="line">
        <input bind:value={name} placeholder="game name" aria-label="Game name" {@attach (el) => el.focus()} />
        <select bind:value={kind} aria-label="2D or 3D">
          <option value="2d">2D</option>
          <option value="3d">3D</option>
        </select>
      </div>

      <textarea bind:value={description} rows="8" placeholder="description" aria-label="Description"></textarea>
    </div>

    {#if error}<p class="error">{error}</p>{/if}

    <div class="row">
      <button class="plain" onclick={onCancel} disabled={creating}>Cancel</button>
      <button class="go" onclick={create} disabled={creating || !name.trim()}>{creating ? 'Creating...' : 'Create'}</button>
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
    width: min(760px, 100%);
    padding: 40px 48px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 48px;
    text-align: center;
  }

  .fields {
    display: grid;
    gap: 12px;
    max-width: 520px;
    margin: 0 auto;
    text-align: left;
  }

  .line {
    display: flex;
    gap: 12px;
  }

  .line input {
    flex: 1;
    min-width: 0;
  }

  .line select {
    flex: none;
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
    color: #ff8a8a;
    font-size: 14px;
  }

  .row {
    display: flex;
    gap: 12px;
    justify-content: center;
    margin-top: 24px;
  }

  .go {
    padding: 10px 40px;
    background: var(--accent);
    border: none;
    border-radius: 10px;
    color: white;
    font-size: 16px;
  }

  .go:disabled {
    opacity: 0.6;
  }

  .plain {
    padding: 10px 24px;
    background: none;
    border: 1px solid var(--line);
    border-radius: 10px;
    font-size: 16px;
  }
</style>
