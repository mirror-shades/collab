<script>
  let { active, status = '', onLogoClick, children } = $props()

  const logoId = $props.id()
  const label = $derived(active ? 'Contacting the server' : status || 'collab')
</script>

{#snippet logo()}
  <svg width="40" height="27" viewBox="0 0 160 108" class:active aria-hidden="true">
    <defs>
      <linearGradient id="{logoId}-back" gradientUnits="userSpaceOnUse" x1="4" y1="-2" x2="156" y2="110">
        <stop stop-color="var(--primary-hi)" />
        <stop offset="20%" stop-color="#4caa8f" />
        <stop offset="35%" stop-color="var(--primary-hi)" />
        <stop offset="50%" stop-color="#1d5547" />
        <stop offset="67%" stop-color="var(--primary-hi)" />
        <stop offset="80%" stop-color="#4caa8f" />
        <stop offset="100%" stop-color="var(--primary)" />
      </linearGradient>
      <linearGradient id="{logoId}-front" gradientUnits="userSpaceOnUse" x1="12" y1="18" x2="148" y2="90">
        <stop stop-color="var(--primary)" />
        <stop offset="28%" stop-color="var(--mint)" />
        <stop offset="55%" stop-color="var(--text)" />
        <stop offset="80%" stop-color="var(--mint)" />
        <stop offset="100%" stop-color="var(--primary)" />
      </linearGradient>
      <path id="{logoId}-loop" pathLength="100" d="M40 21 C22 21 12 35 12 54
        S22 87 40 87 C74 87 86 21 120 21 C138 21 148 35 148 54
        S138 87 120 87 C87 87 72 21 40 21Z" />
      <clipPath id="{logoId}-ribbon">
        <use href="#{logoId}-under" />
        <use href="#{logoId}-over" />
      </clipPath>
    </defs>
    <path id="{logoId}-under" fill="url(#{logoId}-back)" d="M0 54 C0 28 16 9 40 9 C80 9 95 75 121 75
      C140 75 151 59 151 37 L157 42 L160 54 C160 80 144 99 120 99
      C80 99 65 33 32 33 C21 38 9 49 1 65 Q0 62 0 59Z" />
    <path id="{logoId}-over" fill="url(#{logoId}-front)" d="M0 59 C5 44 17 33 32 33 C19 50 20 75 40 75
      C68 75 80 9 120 9 C144 9 160 28 160 54 C152 37 138 33 121 33
      C93 33 80 99 40 99 C17 99 0 82 0 59Z" />
    <g class="loading" clip-path="url(#{logoId}-ribbon)">
      <rect width="160" height="108" fill="#16574b" opacity="0.6" />
      <!-- Each dash plus its gap spans one loop, keeping their bright ends together. -->
      <g class="trail" fill="none" stroke-width="30" stroke-linecap="round">
        <use href="#{logoId}-loop" stroke="#48caaa" stroke-dasharray="28 72" opacity="0.45" />
        <use href="#{logoId}-loop" stroke="#56e9c0" stroke-dasharray="18 82" opacity="0.7" />
        <use href="#{logoId}-loop" stroke="#87ffda" stroke-dasharray="10 90" />
        <use href="#{logoId}-loop" stroke="#fff" stroke-dasharray="3 97" />
      </g>
    </g>
  </svg>
{/snippet}

<header>
  {#if onLogoClick}
    <button class="logo clickable" onclick={onLogoClick} aria-label="Back to project select" title="All games">
      {@render logo()}
    </button>
  {:else}
    <span class="logo" role="img" aria-label={label} title={label}>
      {@render logo()}
    </span>
  {/if}
  {@render children()}
</header>

<style>
  header {
    height: 64px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 20px;
    /* Reserve the right end for the app menu. */
    padding: 0 72px 0 24px;
    border-bottom: 1px solid var(--line);
  }

  .logo {
    display: flex;
    flex: none;
  }

  .clickable {
    padding: 0;
    cursor: pointer;
  }

  .clickable:hover {
    filter: brightness(1.2);
  }

  .loading {
    opacity: 0;
  }

  .active .loading {
    opacity: 1;
  }

  .trail {
    filter: blur(5px);
  }

  @media (prefers-reduced-motion: no-preference) {
    .loading {
      transition: opacity 180ms ease-in-out;
    }

    @starting-style {
      .active .loading {
        opacity: 0;
      }
    }

    .trail {
      animation: trace 1.8s linear infinite paused;
    }

    .active .trail {
      animation-play-state: running;
    }
  }

  @keyframes trace {
    to { stroke-dashoffset: 100; }
  }

  @media (max-width: 1050px) {
    header {
      gap: 10px;
    }
  }
</style>
