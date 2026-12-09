<script>
  import { onMount } from 'svelte'
  import { api, errText } from './api.js'
  import Avatar from './Avatar.svelte'

  let { onBack } = $props()

  let profile = $state(null)
  let error = $state('')
  let loading = $state(true)
  let show = $state('all') // all | submissions | generations

  async function load() {
    loading = true
    error = ''
    try {
      profile = await api().Profile()
    } catch (e) {
      error = errText(e)
    } finally {
      loading = false
    }
  }
  onMount(load)

  // ---- the contribution graph: 53 weeks, Sunday to Saturday, ending today ----
  const pad = (n) => String(n).padStart(2, '0')
  const dayKey = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

  const submissions = $derived(profile?.submissions ?? [])
  const generations = $derived(profile?.generations ?? [])

  // counts per local day, of what the graph is showing
  const perDay = $derived.by(() => {
    const m = new Map()
    const add = (t, field) => {
      const k = dayKey(new Date(t))
      const c = m.get(k) ?? { submissions: 0, generations: 0 }
      c[field]++
      m.set(k, c)
    }
    if (show !== 'generations') for (const s of submissions) add(s.time, 'submissions')
    if (show !== 'submissions') for (const g of generations) add(g.time, 'generations')
    return m
  })

  const weeks = $derived.by(() => {
    const today = new Date()
    today.setHours(0, 0, 0, 0)
    const start = new Date(today)
    start.setDate(start.getDate() - start.getDay() - 52 * 7) // a Sunday, 52 weeks before this one
    const out = []
    for (let d = new Date(start); d <= today; d.setDate(d.getDate() + 1)) {
      if (d.getDay() === 0) out.push([])
      const c = perDay.get(dayKey(d)) ?? { submissions: 0, generations: 0 }
      out[out.length - 1].push({ date: new Date(d), ...c, total: c.submissions + c.generations })
    }
    return out
  })

  // shade by quartiles of the busy days, so one huge day doesn't wash out the rest
  const levels = $derived.by(() => {
    const counts = weeks.flat().map((d) => d.total).filter((n) => n > 0).sort((a, b) => a - b)
    const q = (f) => counts[Math.min(counts.length - 1, Math.floor(f * counts.length))] ?? 1
    return [q(0.25), q(0.5), q(0.75)]
  })
  const level = (n) => (n === 0 ? 0 : n <= levels[0] ? 1 : n <= levels[1] ? 2 : n <= levels[2] ? 3 : 4)

  // a month's name over the first week that starts in it
  const monthLabels = $derived(
    weeks.map((w, i) => {
      const m = w[0].date.getMonth()
      return i === 0 || m !== weeks[i - 1][0].date.getMonth() ? MONTHS[m] : ''
    })
  )

  const yearTotal = $derived(weeks.flat().reduce((n, d) => n + d.total, 0))

  const tip = (d) => {
    const when = d.date.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric', year: 'numeric' })
    if (!d.total) return `Nothing on ${when}`
    const parts = []
    if (d.submissions) parts.push(`${d.submissions} submission${d.submissions === 1 ? '' : 's'}`)
    if (d.generations) parts.push(`${d.generations} generation${d.generations === 1 ? '' : 's'}`)
    return `${parts.join(', ')} on ${when}`
  }

  // ---- spending ----
  // Pixel Lab bills some calls in dollars and some in subscription
  // generations, with no fixed rate between them: the two are kept apart.
  function sum(list) {
    let usd = 0
    let gens = 0
    for (const c of list) {
      usd += c.usd ?? 0
      gens += c.generations ?? 0
    }
    return { usd, gens, count: list.length }
  }

  const startOfMonth = (back = 0) => {
    const d = new Date()
    return new Date(d.getFullYear(), d.getMonth() - back, 1)
  }

  const spend = $derived.by(() => {
    const since = (t) => generations.filter((g) => new Date(g.time) >= t)
    return {
      month: sum(since(startOfMonth(0))),
      year: sum(since(startOfMonth(11))),
      all: sum(generations),
    }
  })

  // the last 12 months, oldest first, for the bars
  const months = $derived.by(() => {
    const out = []
    for (let back = 11; back >= 0; back--) {
      const from = startOfMonth(back)
      const to = startOfMonth(back - 1)
      const s = sum(generations.filter((g) => new Date(g.time) >= from && new Date(g.time) < to))
      out.push({ label: MONTHS[from.getMonth()], year: from.getFullYear(), ...s })
    }
    return out
  })
  const barMax = $derived(Math.max(...months.map((m) => m.usd), 0))
  const anyUSD = $derived(spend.all.usd > 0)

  const byKind = $derived.by(() => {
    const m = new Map()
    for (const g of generations) {
      const k = g.kind || 'other'
      m.set(k, [...(m.get(k) ?? []), g])
    }
    return [...m].map(([kind, list]) => ({ kind, ...sum(list) })).sort((a, b) => b.usd - a.usd || b.count - a.count)
  })

  const money = (v) => `$${v.toFixed(2)}`
  const itemMoney = (v) => (v > 0 && v < 0.01 ? '<$0.01' : money(v))
  const gensText = (n) => `${Number.isInteger(n) ? n : n.toFixed(1)} generation${n === 1 ? '' : 's'}`
  const cost = (c) => {
    const parts = []
    if (c.usd != null) parts.push((estimated(c.kind) ? '≈' : '') + itemMoney(c.usd))
    if (c.generations) parts.push(gensText(c.generations))
    return parts.join(' · ') || '—'
  }
  const KIND_NAMES = {
    image: 'Picture',
    character: 'Character',
    animate: 'Animation',
    tileset: 'Tileset',
    edit: 'Edit',
    unzoom: 'Shrink',
    sound: 'Sound effect',
    music: 'Music',
    voice: 'Voice line',
  }
  const kindName = (k) => KIND_NAMES[k] ?? k.charAt(0).toUpperCase() + k.slice(1)

  // Sound, music and voices come from fal.ai, which doesn't say what a
  // request cost: the server records each model's list price, an estimate.
  const SOUND_KINDS = ['sound', 'music', 'voice']
  const estimated = (k) => SOUND_KINDS.includes(k)
  const split = $derived({
    art: sum(generations.filter((g) => !estimated(g.kind))),
    sound: sum(generations.filter((g) => estimated(g.kind))),
  })
  const shortDate = (t) => new Date(t).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })

  const recentGen = $derived([...generations].reverse().slice(0, 15))
  const recentSub = $derived(submissions.slice(0, 15))
</script>

<div class="screen">
  <header>
    <button class="back" onclick={onBack} title="Back" aria-label="Back">
      <svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M15 6l-6 6 6 6" fill="none" stroke="currentColor" stroke-width="2" /></svg>
      Profile
    </button>
    <button class="btn small" onclick={load} disabled={loading}>{loading ? 'Loading...' : 'Refresh'}</button>
  </header>

  <div class="body">
    {#if error}
      <p class="error">{error}</p>
    {:else if !profile}
      <p class="empty">Loading...</p>
    {:else}
      <section class="who">
        <Avatar src={profile.avatar} name={profile.name || profile.login} size={64} />
        <div>
          <h1>{profile.name || profile.login}</h1>
          {#if profile.login && profile.login !== profile.name}<p class="login">{profile.login}</p>{/if}
        </div>
      </section>

      <section>
        <div class="section-head">
          <h2>{yearTotal} {show === 'submissions' ? 'submission' : show === 'generations' ? 'generation' : 'contribution'}{yearTotal === 1 ? '' : 's'} in the last year</h2>
          <div class="seg" role="radiogroup" aria-label="Show">
            <button role="radio" aria-checked={show === 'all'} class:on={show === 'all'} onclick={() => (show = 'all')}>All</button>
            <button role="radio" aria-checked={show === 'submissions'} class:on={show === 'submissions'} onclick={() => (show = 'submissions')}>Submissions</button>
            <button role="radio" aria-checked={show === 'generations'} class:on={show === 'generations'} onclick={() => (show = 'generations')}>Generations</button>
          </div>
        </div>

        <div class="graph-wrap">
          <div class="graph">
            <div class="days" aria-hidden="true">
              <span></span><span>Mon</span><span></span><span>Wed</span><span></span><span>Fri</span><span></span>
            </div>
            <div class="grid">
              <div class="months" aria-hidden="true">
                {#each monthLabels as m, i (i)}<span>{m}</span>{/each}
              </div>
              <div class="weeks">
                {#each weeks as w, i (i)}
                  <div class="week">
                    {#each w as d (d.date.getTime())}
                      <span class="cell l{level(d.total)}" title={tip(d)}></span>
                    {/each}
                  </div>
                {/each}
              </div>
            </div>
          </div>
          <div class="legend" aria-hidden="true">
            Less
            {#each [0, 1, 2, 3, 4] as l}<span class="cell l{l}"></span>{/each}
            More
          </div>
        </div>
        {#if profile.submissionsError}<p class="note warn">{profile.submissionsError}</p>{/if}
        {#if profile.generationsError}<p class="note warn">{profile.generationsError}</p>{/if}
      </section>

      <section>
        <h2>Generation spending</h2>
        <div class="tiles">
          {#each [['This month', spend.month], ['Last 12 months', spend.year], ['All time', spend.all]] as [name, s] (name)}
            <div class="tile">
              <span class="tile-name">{name}</span>
              <span class="tile-value">{money(s.usd)}</span>
              <span class="tile-sub">{s.count} request{s.count === 1 ? '' : 's'}{s.gens ? ` · ${gensText(s.gens)}` : ''}</span>
            </div>
          {/each}
        </div>

        {#if split.sound.count}
          <p class="note">
            All time: art {money(split.art.usd)}{split.art.gens ? ` and ${gensText(split.art.gens)}` : ''} (Pixel Lab) · sound
            ≈{money(split.sound.usd)} (fal.ai). Sound, music and voice amounts are fal.ai's list prices for what was asked, so they're estimates.
          </p>
        {/if}

        {#if anyUSD}
          <div class="bars" role="img" aria-label="Dollars spent each month for the last 12 months">
            {#each months as m (m.label + m.year)}
              <div class="bar-col" title="{m.label} {m.year}: {money(m.usd)} · {m.count} request{m.count === 1 ? '' : 's'}">
                <span class="bar-value">{m.usd ? money(m.usd) : ''}</span>
                <span class="bar" style:height="{barMax ? Math.max(m.usd ? 2 : 0, (m.usd / barMax) * 100) : 0}%"></span>
                <span class="bar-label">{m.label}</span>
              </div>
            {/each}
          </div>
        {/if}

        {#if byKind.length}
          <table class="kinds">
            <thead><tr><th>Kind</th><th>Requests</th><th>Dollars</th><th>Generations</th></tr></thead>
            <tbody>
              {#each byKind as k (k.kind)}
                <tr><td>{kindName(k.kind)}</td><td>{k.count}</td><td>{estimated(k.kind) ? '≈' : ''}{money(k.usd)}</td><td>{k.gens ? gensText(k.gens).split(' ')[0] : '—'}</td></tr>
              {/each}
            </tbody>
          </table>
        {:else if !profile.generationsError}
          <p class="empty">No generations yet</p>
        {/if}
      </section>

      <div class="lists">
        <section>
          <h2>Recent generations</h2>
          {#each recentGen as g, i (i)}
            <div class="item">
              <div class="item-main">
                <span class="item-title">{g.description || kindName(g.kind)}</span>
                <span class="item-meta">{kindName(g.kind)}{g.game ? ` · ${g.game}` : ''} · {shortDate(g.time)}{g.status && g.status !== 'completed' ? ` · ${g.status}` : ''}</span>
              </div>
              <span class="item-cost">{cost(g)}</span>
            </div>
          {:else}
            <p class="empty">Nothing yet</p>
          {/each}
        </section>

        <section>
          <h2>Recent submissions</h2>
          {#each recentSub as s, i (i)}
            <div class="item">
              <div class="item-main">
                <span class="item-title">{s.title}</span>
                <span class="item-meta">{s.game} · {shortDate(s.time)}{s.merged ? '' : ' · not merged'}</span>
              </div>
            </div>
          {:else}
            <p class="empty">Nothing yet</p>
          {/each}
        </section>
      </div>
    {/if}
  </div>
</div>

<style>
  .screen {
    display: flex;
    flex-direction: column;
    height: 100vh;
  }

  header {
    height: 64px;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    /* the menu button from App sits in the last 72px */
    padding: 0 72px 0 24px;
    border-bottom: 1px solid var(--line);
  }

  .back {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 40px;
    padding: 0 8px;
    margin-left: -8px;
    font-size: 16px;
    font-weight: 600;
  }

  .back svg {
    color: var(--dim);
  }

  .back:hover {
    background: var(--raised);
  }

  .body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 32px 56px 56px;
  }

  .body > section,
  .lists {
    max-width: 920px;
    margin: 0 auto 40px;
  }

  .who {
    display: flex;
    align-items: center;
    gap: 20px;
  }

  h1 {
    margin: 0;
    font-size: 28px;
    font-weight: 700;
    letter-spacing: -0.3px;
  }

  .login {
    margin: 4px 0 0;
    font-family: var(--mono);
    font-size: 13px;
    color: var(--dim);
  }

  h2 {
    margin: 0 0 16px;
    font-size: 16px;
    font-weight: 600;
  }

  .section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    flex-wrap: wrap;
    margin-bottom: 16px;
  }

  .section-head h2 {
    margin: 0;
  }

  .seg {
    display: flex;
    padding: 3px;
    background: var(--sunk);
  }

  .seg button {
    height: 28px;
    padding: 0 12px;
    font-size: 13px;
    color: var(--dim);
  }

  .seg button.on {
    background: var(--raised);
    color: var(--text);
    font-weight: 600;
  }

  /* ---- graph ---- */
  .graph-wrap {
    padding: 20px;
    background: var(--sunk);
    overflow-x: auto;
  }

  .graph {
    display: flex;
    gap: 6px;
    width: max-content;
    margin: 0 auto;
  }

  .days {
    display: grid;
    grid-template-rows: repeat(7, 12px);
    gap: 3px;
    margin-top: 20px;
    font-size: 10px;
    line-height: 12px;
    color: var(--dim);
  }

  .months {
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: 12px;
    gap: 3px;
    height: 20px;
    font-size: 10px;
    color: var(--dim);
  }

  .months span {
    white-space: nowrap;
    overflow: visible;
  }

  .weeks {
    display: flex;
    gap: 3px;
  }

  .week {
    display: grid;
    grid-template-rows: repeat(7, 12px);
    gap: 3px;
  }

  .cell {
    display: block;
    width: 12px;
    height: 12px;
  }

  .l0 {
    background: var(--raised);
  }

  .l1 {
    background: #1d5547;
  }

  .l2 {
    background: #23725f;
  }

  .l3 {
    background: #4caa8f;
  }

  .l4 {
    background: var(--mint);
  }

  .legend {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 3px;
    margin-top: 12px;
    font-size: 11px;
    color: var(--dim);
  }

  .legend .cell {
    width: 10px;
    height: 10px;
  }

  .legend .cell:first-of-type {
    margin-left: 4px;
  }

  .legend .cell:last-of-type {
    margin-right: 4px;
  }

  .note {
    margin: 10px 0 0;
    font-size: 13px;
    line-height: 1.5;
  }

  .warn {
    color: var(--warn);
  }

  /* ---- spending ---- */
  .tiles {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 2px;
  }

  .tile {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 18px 20px;
    background: var(--raised);
  }

  .tile-name {
    font-size: 13px;
    color: var(--dim);
  }

  .tile-value {
    font-size: 26px;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }

  .tile-sub {
    font-size: 13px;
    color: var(--muted);
  }

  .bars {
    display: grid;
    grid-template-columns: repeat(12, 1fr);
    gap: 6px;
    height: 160px;
    margin-top: 2px;
    padding: 16px 20px 12px;
    background: var(--sunk);
  }

  .bar-col {
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    align-items: stretch;
    min-width: 0;
  }

  .bar-value {
    font-size: 10px;
    color: var(--dim);
    text-align: center;
    white-space: nowrap;
    overflow: hidden;
    margin-bottom: 4px;
    font-variant-numeric: tabular-nums;
  }

  .bar {
    display: block;
    background: var(--primary);
  }

  .bar-col:hover .bar {
    background: var(--mint);
  }

  .bar-label {
    margin-top: 6px;
    font-size: 11px;
    color: var(--dim);
    text-align: center;
  }

  .kinds {
    width: 100%;
    margin-top: 2px;
    border-collapse: collapse;
    font-size: 14px;
    font-variant-numeric: tabular-nums;
  }

  .kinds th {
    padding: 10px 20px;
    text-align: left;
    font-size: 12px;
    font-weight: 600;
    color: var(--dim);
    background: var(--sunk);
  }

  .kinds td {
    padding: 10px 20px;
    border-bottom: 1px solid var(--line);
  }

  .kinds th:not(:first-child),
  .kinds td:not(:first-child) {
    text-align: right;
  }

  /* ---- lists ---- */
  .lists {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 40px;
  }

  .item {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 16px;
    padding: 12px 0;
    border-bottom: 1px solid var(--line);
  }

  .item-main {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }

  .item-title {
    font-size: 14px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .item-meta {
    font-size: 12px;
    color: var(--dim);
  }

  .item-cost {
    flex: none;
    font-size: 13px;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }

  .empty {
    color: var(--dim);
    font-size: 14px;
    margin: 16px 0;
  }

  @media (max-width: 760px) {
    .body {
      padding: 24px 16px 40px;
    }

    .tiles,
    .lists {
      grid-template-columns: 1fr;
    }
  }
</style>
