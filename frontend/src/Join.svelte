<script>
  // onDone gets the code; Setup redeems it along with your name.
  // error: why the last code was refused, when Setup sent you back.
  let { onDone, code = '', error = '' } = $props()

  let invite = $state(code)

  const ready = $derived(invite.trim() !== '')

  function next() {
    if (ready) onDone(invite.trim())
  }
</script>

<div class="page">
  <section class="box">
    <div class="grid">
      <input
        id="inv"
        bind:value={invite}
        placeholder="invite code"
        spellcheck="false"
        autocomplete="off"
        {@attach (el) => el.focus()}
        onkeydown={(e) => e.key === 'Enter' && next()}
      />
    </div>

    {#if error}<p class="error">{error}</p>{/if}

    <button class="go" onclick={next} disabled={!ready}>Enter</button>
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

  .grid {
    display: grid;
    justify-items: center;
    max-width: 320px;
    margin: 0 auto;
  }

  .grid input {
    width: 100%;
    text-align: center;
    font-size: 18px;
    letter-spacing: 0.08em;
  }

  .error {
    color: #ff8a8a;
    font-size: 14px;
  }

  .go {
    margin-top: 24px;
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
</style>
