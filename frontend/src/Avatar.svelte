<script>
  // A person's picture from the studio server. If there is none, or it
  // will not load, their initial stands in.
  let { src = '', name = '', size = 18 } = $props()

  let failed = $state(false)
  $effect(() => {
    src // a new picture gets a new try
    failed = false
  })

  const initial = $derived((name || '?').trim().charAt(0).toUpperCase())
</script>

{#if src && !failed}
  <img class="avatar" {src} alt="" title={name} width={size} height={size} onerror={() => (failed = true)} />
{:else}
  <span class="avatar initial" title={name} style:width="{size}px" style:height="{size}px" style:font-size="{Math.round(size * 0.55)}px">{initial}</span>
{/if}

<style>
  .avatar {
    display: inline-block;
    flex: none;
    vertical-align: middle;
    border-radius: 4px;
    background: var(--card);
  }

  .initial {
    display: inline-grid;
    place-items: center;
    color: var(--text);
    border: 1px solid var(--line);
    line-height: 1;
  }
</style>
