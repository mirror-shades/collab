<script>
  import { onMount } from 'svelte'
  import { api } from './api.js'
  import Setup from './Setup.svelte'
  import Projects from './Projects.svelte'
  import Project from './Project.svelte'

  // screens: loading, setup, projects, project
  let screen = $state('loading')
  let error = $state('')

  onMount(async () => {
    if (!api()) {
      error = 'Open this window through the collab app.'
      return
    }
    const s = await api().GetSetup()
    screen = s.configured ? 'projects' : 'setup'
  })
</script>

{#if error}
  <p class="center">{error}</p>
{:else if screen === 'setup'}
  <Setup onDone={() => (screen = 'projects')} />
{:else if screen === 'projects'}
  <Projects onOpen={() => (screen = 'project')} onSetup={() => (screen = 'setup')} />
{:else if screen === 'project'}
  <Project onBack={() => (screen = 'projects')} onSetup={() => (screen = 'setup')} />
{/if}

<style>
  :global(*) {
    box-sizing: border-box;
  }

  :global(body) {
    margin: 0;
    background: var(--bg);
    color: var(--text);
    font-family: 'Segoe UI', system-ui, sans-serif;
    color-scheme: dark;
    --bg: #141418;
    --panel: #1b1b22;
    --card: #202029;
    --line: #30303c;
    --line-hi: #4a4a5a;
    --text: #e8e8ee;
    --dim: #8b8b98;
    --accent: #2b5cff;
    --pick: #3a3424;
    --pick-line: #d9b95c;
  }

  :global(button) {
    font: inherit;
    color: inherit;
    cursor: pointer;
  }

  :global(input),
  :global(select),
  :global(textarea) {
    font: inherit;
    color: var(--text);
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: 8px;
    padding: 10px 12px;
  }

  :global(input:focus),
  :global(select:focus),
  :global(textarea:focus) {
    outline: none;
    border-color: var(--line-hi);
  }

  .center {
    margin-top: 40vh;
    text-align: center;
    color: var(--dim);
  }
</style>
