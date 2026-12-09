<script>
  import { api, errText } from './api.js'

  // onDone gets the code once the server says it is good; Setup redeems it
  // along with your name. error: why the last code was refused, when Setup
  // sent you back.
  let { onDone, code = '', error = '' } = $props()

  let invite = $state(code)
  let problem = $state(error)
  let checking = $state(false)

  const ready = $derived(invite.trim() !== '' && !checking)

  async function next() {
    if (!ready) return
    const c = invite.trim()
    checking = true
    problem = ''
    try {
      await api().CheckInvite(c)
      onDone(c)
    } catch (e) {
      problem = errText(e)
    } finally {
      checking = false
    }
  }
</script>

<div class="page">
  <section class="box">
    <input
      bind:value={invite}
      placeholder="Invite code"
      aria-label="Invite code"
      class:bad={!!problem}
      oninput={() => (problem = '')}
      spellcheck="false"
      autocomplete="off"
      {@attach (el) => el.focus()}
      onkeydown={(e) => e.key === 'Enter' && next()}
    />

    {#if problem}<p class="error">{problem}</p>{/if}

    <button class="btn primary go" onclick={next} disabled={!ready}>{checking ? 'Checking...' : 'Continue'}</button>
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
    gap: 16px;
  }

  input {
    height: 52px;
    font-family: var(--mono);
    font-size: 18px;
    letter-spacing: 2px;
  }

  input::placeholder {
    font-family: Inter, 'Segoe UI', system-ui, sans-serif;
    letter-spacing: 0;
  }

  input.bad {
    border-color: var(--warn-line);
  }

  .error {
    margin: -8px 0 0;
  }

  .go {
    height: 48px;
    font-size: 16px;
  }
</style>
