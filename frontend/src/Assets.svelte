<script>
  import { onMount } from 'svelte'
  import { api, errText, ago } from './api.js'

  // what you can make, and the folder each goes to by default when added
  const KINDS = [
    { id: 'image', label: 'Picture', folder: 'assets/art' },
    { id: 'character', label: 'Character', folder: 'assets/art/characters' },
    { id: 'animate', label: 'Animation', folder: 'assets/art/animations' },
    { id: 'tileset', label: 'Tileset', folder: 'assets/art/tiles' },
    { id: 'sound', label: 'Sound', folder: 'assets/audio/sfx', audio: true },
    { id: 'music', label: 'Music', folder: 'assets/audio/music', audio: true },
    { id: 'voice', label: 'Voice', folder: 'assets/audio/voices', audio: true },
  ]
  const isAudio = (k) => !!KINDS.find((x) => x.id === k)?.audio
  const kindLabel = (k) => KINDS.find((x) => x.id === k)?.label ?? k
  const VIEWS = [
    { id: '', label: 'Any' },
    { id: 'side', label: 'Side' },
    { id: 'low-top-down', label: 'Low top-down' },
    { id: 'high-top-down', label: 'High top-down' },
  ]

  let features = $state(null) // what the server can make; null while asking
  const enabled = $derived(features === null ? null : features.art || features.sound)
  const kinds = $derived(KINDS.filter((k) => !features || (k.audio ? features.sound : features.art)))
  let seconds = $state(2) // sound and music length
  let vocals = $state(false)
  let voice = $state('af_heart')
  let speed = $state(1)
  let soundURL = $state('') // the selected sound, loaded to play
  let soundFor = '' // which file soundURL is
  let items = $state([])
  let message = $state('')
  let now = $state(Date.now())

  // the form
  let kind = $state('image')
  let description = $state('')
  let name = $state('')
  let size = $state(32) // image: square side; character: sprite size
  let view = $state('')
  let noBackground = $state(true)
  let best = $state(false)
  let directions = $state(8)
  let reference = $state('') // a file, absolute or inside the game
  let frames = $state(8)
  let lower = $state('')
  let upper = $state('')
  let transition = $state('')
  let tile = $state(16)
  let starting = $state(false)

  // the gallery
  let selectedId = $state('')
  const selected = $derived(items.find((i) => i.id === selectedId))
  let addFolder = $state('')
  let addName = $state('')
  let overwrite = $state(false)
  let adding = $state(false)
  let frame = $state(0) // the animation preview's current frame
  let change = $state('') // what to change, for Edit
  let editing = $state(false)

  // the studio's shared library: what other games shared
  let mode = $state('made') // made | library | packs
  let library = $state([])
  let libraryMessage = $state('')
  let libraryLoading = $state(false)
  let librarySelectedId = $state('')
  let libraryItem = $state(null) // the selected entry, with its files
  let libFolder = $state('assets/art')
  let libName = $state('')
  let libOverwrite = $state(false)
  let libAdding = $state(false)
  let publishing = $state(false)
  let libSearch = $state('')
  let libKind = $state('')
  let searchTimer = 0
  let searchSeq = 0

  // the third-party catalog: free packs curated on the studio server
  let packs = $state([])
  let packsCached = $state(false)
  let packsMessage = $state('')
  let packsLoading = $state(false)
  let packSelectedId = $state('')
  let packItem = $state(null) // the selected pack, with its files
  let packFolder = $state('')
  let packName = $state('')
  let packOverwrite = $state(false)
  let packAdding = $state(false)
  let packSearch = $state('')
  let packKind = $state('')

  // the pack kinds, in the order the tab shows them
  const PACK_KINDS = [
    { id: 'tiles', label: 'Tiles' },
    { id: 'sprites', label: 'Sprites' },
    { id: 'ui', label: 'UI' },
    { id: 'sfx', label: 'Sound' },
    { id: 'music', label: 'Music' },
  ]
  const packKindLabel = (k) => PACK_KINDS.find((x) => x.id === k)?.label ?? k
  const isPackAudio = (k) => k === 'sfx' || k === 'music'
  const tagText = (tags) => (tags ?? []).join(' ')
  const packKindList = $derived(PACK_KINDS.filter((k) => packs.some((p) => p.kind === k.id)))
  const shownPacks = $derived(
    packs.filter((p) => {
      if (packKind && p.kind !== packKind) return false
      const q = packSearch.trim().toLowerCase()
      if (!q) return true
      return [p.id, p.name, p.author, p.description, tagText(p.tags)].some((s) => (s ?? '').toLowerCase().includes(q))
    })
  )
  const fmtBytes = (n) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : n >= 1 << 10 ? `${Math.round(n / (1 << 10))} KB` : `${n} B`)
  const packThumbURL = (p) => (p?.thumb ? `data:image/png;base64,${p.thumb}` : '')

  const kindFolder = (k) => KINDS.find((x) => x.id === k)?.folder ?? 'assets/art'
  const fileURL = (f) =>
    `data:${{ png: 'image/png', wav: 'audio/wav', ogg: 'audio/ogg', mp3: 'audio/mpeg' }[f.ext] ?? 'application/octet-stream'};base64,${f.data}`
  const thumbURL = (it) => (it.thumb ? `data:image/png;base64,${it.thumb}` : '')

  async function loadLibrary(q = libSearch, k = libKind) {
    const seq = ++searchSeq
    libraryLoading = true
    libraryMessage = ''
    try {
      const found = (await api().LibraryList(q.trim(), k)) ?? []
      if (seq !== searchSeq) return
      library = found
    } catch (e) {
      if (seq !== searchSeq) return
      library = []
      libraryMessage = errText(e)
    } finally {
      if (seq === searchSeq) libraryLoading = false
    }
  }

  // search the studio library as you type; the server ranks the matches
  $effect(() => {
    const q = libSearch
    const k = libKind
    if (mode !== 'library') return
    clearTimeout(searchTimer)
    searchTimer = setTimeout(() => loadLibrary(q, k), 250)
    return () => clearTimeout(searchTimer)
  })

  function showLibrary() {
    mode = 'library'
    selectedId = ''
  }

  function selectLibrary(id) {
    librarySelectedId = id
    libraryItem = null
    libOverwrite = false
    const it = library.find((i) => i.id === id)
    if (it) {
      libFolder = kindFolder(it.kind)
      libName = it.name
    }
    api()
      .LibraryShow(id)
      .then((i) => librarySelectedId === id && (libraryItem = i))
      .catch((e) => (libraryMessage = errText(e)))
  }

  async function addFromLibrary() {
    if (!libraryItem || libAdding) return
    libAdding = true
    libraryMessage = ''
    try {
      const where = await api().LibraryAdd(libraryItem.id, libFolder, libName, libOverwrite)
      libraryMessage = `Added to the game as ${where}. Commit it with your work (or ask your assistant to hook it up).`
      libOverwrite = false
    } catch (e) {
      libraryMessage = errText(e)
    } finally {
      libAdding = false
    }
  }

  // share the selected draft with the studio's other games
  async function publish() {
    if (!selected || publishing) return
    publishing = true
    message = ''
    try {
      const it = await api().LibraryPublish(selected.id)
      message = `Shared with the studio as ${it.name}. Other games can pick it in the library.`
      await loadLibrary()
    } catch (e) {
      message = errText(e)
    } finally {
      publishing = false
    }
  }

  // third-party packs: list, pick one, add the whole pack
  async function loadPacks() {
    packsLoading = true
    packsMessage = ''
    try {
      const cat = await api().PacksList()
      packs = cat?.packs ?? []
      packsCached = !!cat?.cached
      if (packsCached) packsMessage = 'The studio server is not reachable, so this is the catalog from the last time collab phoned home. Adding needs the server again.'
    } catch (e) {
      packs = []
      packsMessage = errText(e)
    } finally {
      packsLoading = false
    }
  }

  function showPacks() {
    mode = 'packs'
    selectedId = ''
    if (!packs.length) loadPacks()
  }

  function selectPack(id) {
    packSelectedId = id
    packItem = null
    packOverwrite = false
    const p = packs.find((x) => x.id === id)
    if (p) {
      packFolder = p.folder
      packName = p.id
    }
    api()
      .PacksShow(id)
      .then((it) => {
        if (packSelectedId !== id) return
        packItem = it
        packFolder = it.folder
        packName = it.id
      })
      .catch((e) => {
        packsMessage = errText(e)
        packSelectedId = ''
      })
  }

  async function addFromPacks() {
    if (!packItem || packAdding) return
    packAdding = true
    packsMessage = ''
    try {
      const where = await api().PacksAdd(packItem.id, packFolder, packName, packOverwrite)
      packsMessage = `Added to the game at ${where}. The credit is in CREDITS.md; commit it with your work.`
      packOverwrite = false
    } catch (e) {
      packsMessage = errText(e)
    } finally {
      packAdding = false
    }
  }

  // every picture made so far, to start a character or animation from
  const allPics = $derived(
    items.flatMap((i) => (i.status === 'ready' || i.status === 'ingame' ? (i.pics ?? []).filter((p) => !p.audio).map((p) => ({ ...p, label: `${i.name} · ${p.name}` })) : []))
  )

  const canGenerate = $derived(
    enabled &&
      !starting &&
      (kind === 'tileset' ? lower.trim() && upper.trim() : description.trim()) &&
      (kind !== 'animate' || reference)
  )

  onMount(() => {
    refresh()
    api()
      .ArtFeatures()
      .then((f) => {
        features = f
        if (!kinds.some((k) => k.id === kind) && kinds.length) pickKind(kinds[0].id)
      })
      .catch((e) => ((features = { art: false, sound: false, voices: [] }), (message = errText(e))))
    const off = window.runtime?.EventsOn?.('art:changed', refresh)
    const tick = setInterval(() => ((now = Date.now()), (frame += 1)), 150)
    return () => {
      off?.()
      clearInterval(tick)
    }
  })

  async function refresh() {
    try {
      items = (await api().ArtList()) ?? []
    } catch (e) {
      message = errText(e)
    }
  }

  async function generate() {
    if (!canGenerate) return
    starting = true
    message = ''
    try {
      const item = await api().ArtGenerate({
        kind,
        name: name.trim(),
        description: description.trim(),
        width: size,
        height: size,
        noBackground,
        best,
        size,
        directions,
        reference,
        frames,
        lower,
        upper,
        transition,
        tile,
        view: kind === 'animate' || isAudio(kind) ? '' : view,
        seconds,
        vocals,
        voice,
        speed,
      })
      name = ''
      await refresh()
      select(item.id)
    } catch (e) {
      message = errText(e)
    } finally {
      starting = false
    }
  }

  function pickKind(k) {
    if (k === 'sound' && kind !== 'sound') seconds = 2
    if (k === 'music' && kind !== 'music') seconds = 60
    kind = k
    if (k === 'image' && size > 128) size = 32
    if (k === 'character' && size < 32) size = 64
    if (k === 'character' && !reference) directions = 8
  }

  async function chooseReference() {
    try {
      const f = await api().ArtChooseImage()
      if (f) reference = f
    } catch (e) {
      message = errText(e)
    }
  }

  function select(id) {
    selectedId = id
    const it = items.find((i) => i.id === id)
    overwrite = false
    if (it) {
      addFolder = KINDS.find((k) => k.id === it.kind)?.folder ?? 'assets/art'
      addName = it.name
    }
  }

  async function chooseFolder() {
    try {
      const f = await api().ArtChooseFolder(addFolder)
      if (f !== '' || addFolder !== '') addFolder = f || addFolder
    } catch (e) {
      message = errText(e)
    }
  }

  async function addToGame() {
    if (!selected || adding) return
    adding = true
    message = ''
    try {
      const where = await api().ArtAdd(selected.id, addFolder, addName, overwrite)
      message = `Added to the game as ${where}. Commit it with your work (or ask your assistant to hook it up).`
      overwrite = false
      await refresh()
    } catch (e) {
      message = errText(e)
      if (/already exists/.test(message)) overwrite = false
    } finally {
      adding = false
    }
  }

  // edit the selected piece: a new generation, the original kept
  async function edit() {
    if (!selected || editing || !change.trim()) return
    editing = true
    message = ''
    try {
      const it = await api().ArtEdit(selected.id, change, '')
      change = ''
      await refresh()
      select(it.id)
    } catch (e) {
      message = errText(e)
    } finally {
      editing = false
    }
  }

  async function stop() {
    try {
      await api().ArtStop(selected.id)
    } catch (e) {
      message = errText(e)
    }
  }

  async function discard() {
    const id = selected.id
    try {
      await api().ArtDiscard(id)
      selectedId = ''
      await refresh()
    } catch (e) {
      message = errText(e)
    }
  }

  // fill the form from an existing piece, to make another like it
  function again(it) {
    kind = it.kind
    const s = it.settings ?? {}
    if (it.kind === 'tileset') {
      lower = s.lower ?? ''
      upper = s.upper ?? ''
      transition = s.transition ?? ''
      tile = s.tile ?? 16
    } else {
      description = it.description
    }
    if (s.view) view = s.view
    if (it.kind === 'image' && s.size) size = Number(String(s.size).split('x')[0]) || 32
    if (it.kind === 'character') size = s.size ?? 64
    if (s.no_background !== undefined) noBackground = !!s.no_background
    best = !!s.best
    if (s.seconds) seconds = s.seconds
    vocals = !!s.vocals
    if (s.voice) voice = s.voice
    if (s.speed) speed = s.speed
    name = ''
  }

  function startFrom(pic, k) {
    kind = k
    reference = pic.path
    if (k === 'animate') description = ''
  }

  const statusText = (it) =>
    ({
      drawing: `${isAudio(it.kind) ? 'Making' : 'Drawing'} · ${ago(Date.parse(it.started), now).replace(' ago', '')}`,
      ready: it.addedTo?.length ? 'Added' : 'Ready',
      failed: 'Failed',
      ingame: 'In the game',
    })[it.status] ?? it.status

  const refLabel = $derived(
    allPics.find((p) => p.path === reference)?.label ?? (reference ? reference.split(/[\\/]/).pop() : '')
  )
  // af_bella -> Bella (woman)
  const voiceLabel = (v) => `${v.slice(3, 4).toUpperCase()}${v.slice(4)} (${v.startsWith('af_') ? 'woman' : 'man'})`
  const isAnimation = (it) => it.kind === 'animate' && it.pics?.length > 1

  // load the selected sound to play; music is megabytes, so only on demand
  $effect(() => {
    const pic = selected?.pics?.find((p) => p.audio)
    const key = pic ? pic.path : ''
    if (key === soundFor) return
    soundFor = key
    soundURL = ''
    if (!pic) return
    api()
      .ArtSound(pic.path)
      .then((u) => {
        if (soundFor === key) soundURL = u
      })
      .catch((e) => (message = errText(e)))
  })
</script>

<div class="art">
  <aside>
    <div class="form">
      <div class="modes" role="tablist" aria-label="Which assets">
        <button role="tab" aria-selected={mode === 'made'} class:on={mode === 'made'} onclick={() => { mode = 'made'; selectedId = '' }}>Made in this game</button>
        <button role="tab" aria-selected={mode === 'library'} class:on={mode === 'library'} onclick={showLibrary}>Studio library</button>
        <button role="tab" aria-selected={mode === 'packs'} class:on={mode === 'packs'} onclick={showPacks}>Third-party assets</button>
      </div>

      {#if mode === 'made'}
      <div class="kinds" role="radiogroup" aria-label="What to make">
        {#each kinds as k (k.id)}
          <button role="radio" aria-checked={kind === k.id} class:on={kind === k.id} onclick={() => pickKind(k.id)}>{k.label}</button>
        {/each}
      </div>

      {#if kind === 'tileset'}
        <label>Lower ground<input bind:value={lower} placeholder="e.g. deep blue water" /></label>
        <label>Upper ground<input bind:value={upper} placeholder="e.g. sandy beach" /></label>
        <label>In between (optional)<input bind:value={transition} placeholder="e.g. foam and wet sand" /></label>
      {:else}
        <label>
          {kind === 'animate' ? 'What happens' : kind === 'voice' ? 'What to say' : kind === 'music' ? 'Style and mood' : 'Describe it'}
          <textarea
            rows="3"
            bind:value={description}
            placeholder={{ animate: 'e.g. walks to the right', character: 'e.g. a small knight with a blue cape', sound: 'e.g. a short bright coin pickup chime', music: 'e.g. calm chiptune for a forest level, loops', voice: 'e.g. You shall not pass!' }[kind] ?? 'e.g. a red potion bottle'}
            onkeydown={(e) => (e.ctrlKey || e.metaKey) && e.key === 'Enter' && generate()}
          ></textarea>
        </label>
      {/if}

      {#if kind === 'character' || kind === 'animate'}
        <div class="field">
          <span>{kind === 'animate' ? 'First frame' : 'Starting picture (optional)'}</span>
          <div class="row">
            <select bind:value={reference} aria-label="Pick from your assets">
              <option value="">{kind === 'animate' ? 'Pick a picture...' : 'None: draw from the description'}</option>
              {#each allPics as p (p.path)}
                <option value={p.path}>{p.label}</option>
              {/each}
              {#if reference && !allPics.some((p) => p.path === reference)}
                <option value={reference}>{refLabel}</option>
              {/if}
            </select>
            <button class="btn" onclick={chooseReference}>Browse</button>
          </div>
        </div>
      {/if}

      {#if kind === 'sound' || kind === 'music'}
        <div class="grid">
          <label>Length
            <select bind:value={seconds}>
              {#each kind === 'sound' ? [0.5, 1, 2, 3, 5, 10, 20, 30] : [15, 30, 60, 90, 120, 180] as s}<option value={s}>{s} s</option>{/each}
            </select>
          </label>
        </div>
        {#if kind === 'music'}
          <label class="check"><input type="checkbox" bind:checked={vocals} /> Singing (made-up lyrics)</label>
        {/if}
      {:else if kind === 'voice'}
        <div class="grid">
          <label>Voice
            <select bind:value={voice}>
              {#each features?.voices ?? ['af_heart'] as v}<option value={v}>{voiceLabel(v)}</option>{/each}
            </select>
          </label>
          <label>Speed
            <select bind:value={speed}>
              {#each [0.75, 0.9, 1, 1.1, 1.25, 1.5] as s}<option value={s}>{s}×</option>{/each}
            </select>
          </label>
        </div>
      {:else}
      <div class="grid">
        {#if kind === 'image'}
          <label>Size
            <select bind:value={size}>
              {#each [16, 24, 32, 48, 64, 96, 128] as s}<option value={s}>{s} × {s}</option>{/each}
            </select>
          </label>
        {:else if kind === 'character'}
          <label>Size
            <select bind:value={size}>
              {#each [32, 48, 64, 96, 128] as s}<option value={s}>{s} × {s}</option>{/each}
            </select>
          </label>
          <label>Directions
            <select bind:value={directions}>
              <option value={8}>8</option>
              <option value={4} disabled={!reference}>4{reference ? '' : ' (needs a picture)'}</option>
            </select>
          </label>
        {:else if kind === 'animate'}
          <label>Frames
            <select bind:value={frames}>
              {#each [4, 6, 8, 10, 12, 16] as f}<option value={f}>{f}</option>{/each}
            </select>
          </label>
        {:else}
          <label>Tile size
            <select bind:value={tile}>
              {#each [16, 24, 32, 64] as t}<option value={t}>{t} × {t}</option>{/each}
            </select>
          </label>
        {/if}
        {#if kind !== 'animate'}
          <label>Seen from
            <select bind:value={view}>
              {#each VIEWS.filter((v) => kind !== 'tileset' || v.id !== 'side') as v}<option value={v.id}>{v.label}</option>{/each}
            </select>
          </label>
        {/if}
      </div>
      {/if}

      {#if kind === 'image'}
        <label class="check"><input type="checkbox" bind:checked={noBackground} /> Transparent background</label>
        <label class="check"><input type="checkbox" bind:checked={best} /> Best quality (slower)</label>
      {/if}

      <label>Name (optional)<input bind:value={name} placeholder="made from the description" /></label>

      <button class="btn primary big" onclick={generate} disabled={!canGenerate}>
        {starting ? 'Starting...' : 'Generate'}
      </button>
      {/if}
      {#if mode !== 'made'}
        <p class="sub browse-hint">
          {mode === 'library' ? 'Assets shared by the studio’s other games.' : 'Free art and sound curated on the studio server, ready to add whole.'}
        </p>
      {/if}
    </div>
  </aside>

  <main>
    {#if message}
      <div class="message">
        <p>{message}</p>
        <button class="close" aria-label="Dismiss" onclick={() => (message = '')}>
          <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" stroke="currentColor" stroke-width="2" /></svg>
        </button>
      </div>
    {/if}

    {#if mode === 'library'}
      {#if libraryMessage}
        <div class="message">
          <p>{libraryMessage}</p>
          <button class="close" aria-label="Dismiss" onclick={() => (libraryMessage = '')}>
            <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" stroke="currentColor" stroke-width="2" /></svg>
          </button>
        </div>
      {/if}

      {#if librarySelectedId && libraryItem}
        <article class="detail">
          <button class="back" onclick={() => { librarySelectedId = ''; libraryItem = null }}>← Studio library</button>
          <h1>{libraryItem.name}</h1>
          <p class="sub">
            {kindLabel(libraryItem.kind)}{libraryItem.by ? ` · shared by ${libraryItem.by}` : ''}{libraryItem.game ? ` · from ${libraryItem.game}` : ''}
          </p>
          {#if libraryItem.description}<p class="desc">{libraryItem.description}</p>{/if}

          {#if isAudio(libraryItem.kind)}
            <div class="player">
              {#each libraryItem.files as f (f.name)}
                <!-- svelte-ignore a11y_media_has_caption -->
                <audio controls src={fileURL(f)}></audio>
                <span class="sub">{f.name}</span>
              {/each}
            </div>
          {:else}
            <div class="pics" class:many={libraryItem.files.length > 1}>
              {#each libraryItem.files as f (f.name)}
                <figure>
                  <img class="pixel" src={fileURL(f)} alt={f.name} />
                  <figcaption>{f.name}</figcaption>
                </figure>
              {/each}
            </div>
          {/if}

          <section class="add">
            <h2>Add to the game</h2>
            <div class="row">
              <input bind:value={libFolder} aria-label="Folder in the game" placeholder="assets/art" />
            </div>
            <div class="row">
              <input bind:value={libName} aria-label="Name" placeholder="name" />
              <button class="btn primary" onclick={addFromLibrary} disabled={libAdding || !libName.trim()}>{libAdding ? 'Adding...' : libOverwrite ? 'Replace' : 'Add'}</button>
            </div>
            <p class="sub">
              Goes in as {libFolder || '(the game folder)'}/{libName || 'name'}{libraryItem.files.length > 1 ? '/' : '.' + libraryItem.files[0].name.split('.').pop()}
              {#if /already exists/.test(libraryMessage)}
                · <label class="check inline"><input type="checkbox" bind:checked={libOverwrite} /> Replace what's there</label>
              {/if}
            </p>
          </section>
        </article>
      {:else}
        <div class="filters">
          <input bind:value={libSearch} placeholder="Search the library" aria-label="Search the library" />
          <select bind:value={libKind} aria-label="Filter by kind">
            <option value="">Any kind</option>
            {#each kinds as k (k.id)}
              <option value={k.id}>{k.label}</option>
            {/each}
          </select>
        </div>
        <div class="gallery">
          {#each library as it (it.id)}
            <button class="tile" onclick={() => selectLibrary(it.id)}>
              <span class="thumb">
                {#if thumbURL(it)}
                  <img class="pixel" src={thumbURL(it)} alt="" />
                {:else if isAudio(it.kind)}
                  <span class="note">♪</span>
                {:else}
                  <span class="none">!</span>
                {/if}
              </span>
              <span class="tname">{it.name}</span>
              <span class="tmeta">{kindLabel(it.kind)}{it.by ? ` · ${it.by}` : ''}</span>
            </button>
          {:else}
            <p class="empty">
              {libraryLoading
                ? 'Searching the library...'
                : libSearch.trim() || libKind
                  ? 'Nothing matches.'
                  : 'The studio library is empty. Share something from an asset made here.'}
            </p>
          {/each}
        </div>
      {/if}
    {:else if mode === 'packs'}
      {#if packsMessage}
        <div class="message">
          <p>{packsMessage}</p>
          <button class="close" aria-label="Dismiss" onclick={() => (packsMessage = '')}>
            <svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" stroke="currentColor" stroke-width="2" /></svg>
          </button>
        </div>
      {/if}

      {#if packSelectedId && packItem}
        <article class="detail">
          <button class="back" onclick={() => { packSelectedId = ''; packItem = null }}>← Third-party assets</button>
          <h1>{packItem.name}</h1>
          <p class="sub">
            {packKindLabel(packItem.kind)} · {packItem.author} · {packItem.license}
            {packItem.file_count ? ` · ${packItem.file_count} files, ${fmtBytes(packItem.bytes)}` : ''}
          </p>
          {#if packItem.description}<p class="desc">{packItem.description}</p>{/if}
          {#if packItem.tags?.length}
            <p class="tags">{#each packItem.tags as t (t)}<span>{t}</span>{/each}</p>
          {/if}

          {#if packThumbURL(packItem)}
            <div class="preview"><img class="pixel" src={packThumbURL(packItem)} alt="" /></div>
          {:else if isPackAudio(packItem.kind)}
            <p class="sub">♪ A sound pack.</p>
          {/if}

          <section class="files">
            <h2>Files</h2>
            <ul>
              {#each packItem.files ?? [] as f (f.path)}
                <li><span>{f.path}</span><span class="sub">{fmtBytes(f.size)}</span></li>
              {/each}
            </ul>
          </section>

          <p class="sub source-line">From {packItem.source} · {packItem.license}</p>

          <section class="add">
            <h2>Add to the game</h2>
            <div class="row">
              <input bind:value={packFolder} aria-label="Folder in the game" placeholder="assets/art/tiles" />
            </div>
            <div class="row">
              <input bind:value={packName} aria-label="Name" placeholder="pack-name" />
              <button class="btn primary" onclick={addFromPacks} disabled={packAdding || !packName.trim()}>{packAdding ? 'Adding...' : packOverwrite ? 'Replace' : 'Add'}</button>
            </div>
            <p class="sub">
              Goes in as {packFolder || '(the game folder)'}/{packName || packItem.id}/ with {packItem.files?.length ?? 0} files. Adding credits it in CREDITS.md.
              {#if /already exists/.test(packsMessage)}
                · <label class="check inline"><input type="checkbox" bind:checked={packOverwrite} /> Replace what's there</label>
              {/if}
            </p>
          </section>
        </article>
      {:else if packSelectedId}
        <p class="empty">Reading the pack...</p>
      {:else}
        <div class="filters">
          <input bind:value={packSearch} placeholder="Search third-party assets" aria-label="Search third-party assets" />
          <select bind:value={packKind} aria-label="Filter by kind">
            <option value="">Any kind</option>
            {#each packKindList as k (k.id)}
              <option value={k.id}>{k.label}</option>
            {/each}
          </select>
        </div>
        <div class="gallery">
          {#each shownPacks as p (p.id)}
            <button class="tile" onclick={() => selectPack(p.id)}>
              <span class="thumb">
                {#if packThumbURL(p)}
                  <img class="pixel" src={packThumbURL(p)} alt="" />
                {:else if isPackAudio(p.kind)}
                  <span class="note">♪</span>
                {:else}
                  <span class="none">!</span>
                {/if}
              </span>
              <span class="tname">{p.name}</span>
              <span class="tmeta">{packKindLabel(p.kind)} · {p.author}{p.bytes ? ` · ${fmtBytes(p.bytes)}` : ''}</span>
            </button>
          {:else}
            <p class="empty">
              {packsLoading
                ? 'Reading the catalog...'
                : packs.length
                  ? 'Nothing matches.'
                  : packsCached
                    ? 'The last catalog has no packs in it.'
                    : 'No third-party assets yet. Whoever runs the studio server can add packs.'}
            </p>
          {/each}
        </div>
      {/if}
    {:else}
    {#if selected}
      <article class="detail">
        <button class="back" onclick={() => (selectedId = '')}>← All assets</button>
        <h1>{selected.name}</h1>
        <p class="sub">
          {kindLabel(selected.kind)} · {statusText(selected)}{selected.by ? ` · ${selected.by}` : ''}
        </p>
        {#if selected.editOf}<p class="sub">Edit of {selected.editOf}</p>{/if}
        {#if selected.description}<p class="desc">{selected.editOf ? `Change: ${selected.description}` : selected.description}</p>{/if}

        {#if selected.status === 'drawing'}
          <div class="drawing"><span class="spinner"></span> {isAudio(selected.kind) ? 'Making' : 'Drawing'}… you can keep working; it carries on in the background.</div>
        {:else if selected.status === 'failed'}
          <p class="error">{selected.error}</p>
        {/if}

        {#if isAnimation(selected)}
          <div class="preview">
            <img class="pixel" src={selected.pics[frame % selected.pics.length].url} alt="animation preview" />
          </div>
        {/if}

        {#if isAudio(selected.kind) && selected.pics?.length}
          <div class="player">
            {#if soundURL}
              <!-- svelte-ignore a11y_media_has_caption -->
              <audio controls src={soundURL}></audio>
            {:else}
              <span class="spinner"></span>
            {/if}
            <span class="sub">{selected.pics[0].name}</span>
          </div>
        {:else if selected.pics?.length}
          <div class="pics" class:many={selected.pics.length > 1}>
            {#each selected.pics as p (p.name)}
              <figure>
                <img class="pixel" src={p.url} alt={p.name} />
                <figcaption>
                  {p.name}
                  <span class="uses">
                    <button class="inline-link" onclick={() => startFrom(p, 'animate')}>Animate</button>
                    {#if selected.kind !== 'tileset'}
                      · <button class="inline-link" onclick={() => startFrom(p, 'character')}>Make a character</button>
                    {/if}
                  </span>
                </figcaption>
              </figure>
            {/each}
          </div>
        {/if}

        {#if (selected.status === 'ready' || selected.status === 'ingame') && selected.pics?.length && !isAudio(selected.kind)}
          <section class="add">
            <h2>Change it</h2>
            <textarea rows="2" bind:value={change} aria-label="What to change" placeholder="e.g. make the cape blue, give it a sword"></textarea>
            <div class="row">
              <button class="btn primary" onclick={edit} disabled={editing || !change.trim()}>{editing ? 'Starting...' : 'Edit'}</button>
              <span class="sub">Makes a new version{selected.pics.length > 1 ? `, all ${selected.pics.length} pictures alike` : ''}; this one stays as it is.</span>
            </div>
          </section>
        {/if}

        {#if selected.status === 'ready'}
          <section class="add">
            <h2>Add to the game</h2>
            {#if selected.addedTo?.length}
              <p class="sub">Already added as {selected.addedTo.join(', ')}</p>
            {/if}
            <div class="row">
              <input bind:value={addFolder} aria-label="Folder in the game" placeholder="assets/art" />
              <button class="btn" onclick={chooseFolder}>Choose folder</button>
            </div>
            <div class="row">
              <input bind:value={addName} aria-label="Name" placeholder="name" />
              <button class="btn primary" onclick={addToGame} disabled={adding || !addName.trim()}>{adding ? 'Adding...' : overwrite ? 'Replace' : 'Add'}</button>
            </div>
            <p class="sub">
              Goes in as {addFolder || '(the game folder)'}/{addName || 'name'}{selected.pics.length > 1 ? '/' : '.' + selected.pics[0].name.split('.').pop()}
              {#if /already exists/.test(message)}
                · <label class="check inline"><input type="checkbox" bind:checked={overwrite} /> Replace what's there</label>
              {/if}
            </p>
          </section>
        {:else if selected.status === 'ingame'}
          <p class="sub">In the game at {selected.where}</p>
        {/if}

        <div class="row actions">
          {#if selected.status !== 'drawing' && !selected.editOf}
            <button class="btn" onclick={() => again(selected)}>Make another like this</button>
          {/if}
          {#if selected.status === 'drawing'}
            <button class="btn" onclick={stop}>Stop</button>
          {/if}
          {#if selected.status === 'ready'}
            <button class="btn" onclick={publish} disabled={publishing}>{publishing ? 'Sharing...' : 'Share with the studio'}</button>
          {/if}
          {#if selected.status !== 'ingame'}
            <button class="btn" onclick={discard}>{selected.addedTo?.length ? 'Remove from this list' : 'Discard'}</button>
          {/if}
        </div>
      </article>
    {:else}
      <div class="gallery">
        {#each items as it (it.id)}
          <button class="tile" onclick={() => select(it.id)}>
            <span class="thumb">
              {#if isAudio(it.kind) && it.pics?.length}
                <svg class="note" width="40" height="40" viewBox="0 0 24 24" aria-hidden="true">
                  {#if it.kind === 'voice'}
                    <path d="M12 3a3 3 0 0 0-3 3v6a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3zM6 11a6 6 0 0 0 12 0M12 17v4" fill="none" stroke="currentColor" stroke-width="1.6" />
                  {:else}
                    <path d="M9 18V6l11-2v12M9 18a3 3 0 1 1-3-3 3 3 0 0 1 3 3zm11-2a3 3 0 1 1-3-3 3 3 0 0 1 3 3z" fill="none" stroke="currentColor" stroke-width="1.6" />
                  {/if}
                </svg>
              {:else if it.pics?.length}
                <img class="pixel" src={(isAnimation(it) ? it.pics[frame % it.pics.length] : it.pics.find((p) => p.name === 'south.png') ?? it.pics[0]).url} alt="" />
              {:else if it.status === 'drawing'}
                <span class="spinner"></span>
              {:else}
                <span class="none">!</span>
              {/if}
            </span>
            <span class="tname">{it.name}</span>
            <span class="tmeta" class:warn={it.status === 'failed'} class:live={it.status === 'drawing'}>{kindLabel(it.kind)} · {statusText(it)}</span>
          </button>
        {:else}
          <p class="empty">{enabled === false ? 'Asset generation is off on the studio server.' : 'Nothing made yet. Describe something on the left and press Generate.'}</p>
        {/each}
      </div>
    {/if}
    {/if}
  </main>
</div>

<style>
  .art {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 360px 1fr;
  }

  aside {
    min-height: 0;
    min-width: 0;
    overflow-y: auto;
    overflow-x: hidden;
    background: var(--sunk);
  }

  .form {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 24px;
  }

  .kinds {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    padding: 3px;
    background: var(--bg);
  }

  .modes {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
  }

  .modes button {
    height: 32px;
    padding: 0 14px;
    font-size: 13px;
    color: var(--dim);
  }

  .modes button.on {
    background: var(--raised);
    color: var(--text);
    font-weight: 600;
  }

  .browse-hint {
    margin-top: 16px;
    line-height: 1.5;
  }

  .filters {
    display: flex;
    gap: 8px;
    margin-bottom: 16px;
    max-width: 560px;
  }

  .filters input {
    flex: 1;
    min-width: 0;
  }

  .filters select {
    flex: none;
  }

  .player {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-top: 20px;
    max-width: 560px;
  }

  .player audio {
    width: 100%;
  }

  .note {
    color: var(--soft);
    font-size: 30px;
  }

  .kinds button {
    height: 32px;
    font-size: 13px;
    color: var(--dim);
  }

  .kinds button.on {
    background: var(--raised);
    color: var(--text);
    font-weight: 600;
  }

  label,
  .field {
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: 13px;
    color: var(--dim);
  }

  label input,
  label select,
  label textarea,
  .add textarea,
  .field select {
    /* a select is as wide as its longest option unless told otherwise */
    width: 100%;
    min-width: 0;
    color: var(--text);
    font-size: 14px;
    background: var(--bg);
  }

  label textarea,
  .add textarea {
    resize: vertical;
  }

  .grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: 10px;
  }

  .check {
    flex-direction: row;
    align-items: center;
    gap: 8px;
    color: var(--soft);
    font-size: 14px;
  }

  .check input {
    flex: none;
    width: auto;
    height: auto;
    accent-color: var(--primary);
  }

  .check.inline {
    display: inline-flex;
  }

  .row {
    display: flex;
    gap: 2px;
  }

  .row input,
  .row select {
    flex: 1;
    min-width: 0;
  }

  .row :global(.btn) {
    height: 44px;
  }

  .note {
    margin: 0;
    font-size: 12px;
    line-height: 1.5;
    color: var(--dim);
  }

  main {
    min-height: 0;
    overflow-y: auto;
    padding: 32px 40px;
  }

  .message {
    display: flex;
    align-items: flex-start;
    gap: 12px;
    max-width: 760px;
    margin-bottom: 24px;
    padding: 12px 12px 12px 16px;
    background: var(--raised);
  }

  .message p {
    flex: 1;
    margin: 4px 0;
    font-size: 14px;
    line-height: 1.5;
    color: var(--soft);
  }

  .close {
    width: 28px;
    height: 28px;
    display: grid;
    place-items: center;
    color: var(--dim);
  }

  .gallery {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
    gap: 12px;
  }

  .tile {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 10px;
    text-align: left;
    background: var(--sunk);
  }

  .tile:hover {
    background: var(--raised);
  }

  .thumb {
    height: 128px;
    display: grid;
    place-items: center;
    margin-bottom: 6px;
    background: repeating-conic-gradient(#1a3432 0% 25%, #142c2a 0% 50%) 0 0 / 16px 16px;
  }

  .thumb img {
    max-width: 112px;
    max-height: 112px;
    width: 112px;
    height: 112px;
    object-fit: contain;
  }

  .none {
    color: var(--warn);
    font-size: 24px;
    font-weight: 700;
  }

  .tname {
    font-size: 14px;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tmeta {
    font-size: 12px;
    color: var(--dim);
  }

  .tmeta.warn {
    color: var(--warn);
  }

  .tmeta.live {
    color: var(--mint);
  }

  .pixel {
    image-rendering: pixelated;
  }

  .spinner {
    display: inline-block;
    width: 18px;
    height: 18px;
    border: 2px solid var(--line);
    border-top-color: var(--mint);
    border-radius: 50%;
    animation: spin 0.9s linear infinite;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .empty {
    grid-column: 1 / -1;
    color: var(--dim);
    font-size: 14px;
    text-align: center;
    margin: 48px 0;
  }

  .detail {
    max-width: 860px;
  }

  .back {
    padding: 0;
    margin-bottom: 16px;
    font-size: 13px;
    color: var(--dim);
  }

  .back:hover {
    color: var(--text);
  }

  h1 {
    margin: 0 0 6px;
    font-size: 26px;
    font-weight: 700;
  }

  h2 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
  }

  .sub {
    margin: 0;
    font-size: 13px;
    color: var(--dim);
  }

  .desc {
    margin: 12px 0 0;
    font-size: 15px;
    line-height: 1.5;
    color: var(--soft);
  }

  .drawing {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-top: 20px;
    font-size: 14px;
    color: var(--soft);
  }

  .preview {
    display: inline-grid;
    place-items: center;
    margin-top: 20px;
    padding: 12px;
    background: repeating-conic-gradient(#1a3432 0% 25%, #142c2a 0% 50%) 0 0 / 16px 16px;
  }

  .preview img {
    width: 192px;
    height: 192px;
    object-fit: contain;
  }

  .tags {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin: 12px 0 0;
  }

  .tags span {
    padding: 2px 8px;
    font-size: 12px;
    color: var(--dim);
    background: var(--raised);
    border-radius: 999px;
  }

  .files {
    margin-top: 20px;
    max-width: 560px;
  }

  .files ul {
    margin: 8px 0 0;
    padding: 0;
    list-style: none;
    border: 1px solid var(--line);
    border-radius: 8px;
    overflow: hidden;
  }

  .files li {
    display: flex;
    justify-content: space-between;
    gap: 12px;
    padding: 6px 10px;
    font-size: 13px;
    border-top: 1px solid var(--line);
  }

  .files li:first-child {
    border-top: 0;
  }

  .files li span:first-child {
    overflow-wrap: anywhere;
  }

  .source-line {
    margin-top: 12px;
    overflow-wrap: anywhere;
  }

  .pics {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: 12px;
    margin-top: 20px;
  }

  .pics.many {
    grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  }

  figure {
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  figure img {
    width: 100%;
    aspect-ratio: 1;
    object-fit: contain;
    background: repeating-conic-gradient(#1a3432 0% 25%, #142c2a 0% 50%) 0 0 / 16px 16px;
  }

  figcaption {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 12px;
    color: var(--dim);
    font-family: var(--mono);
  }

  .uses {
    font-family: inherit;
  }

  .inline-link {
    padding: 0;
    color: var(--mint);
    font-size: 12px;
  }

  .inline-link:hover {
    text-decoration: underline;
  }

  .add {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin-top: 28px;
    padding-top: 20px;
    border-top: 1px solid var(--line);
    max-width: 560px;
  }

  .actions {
    margin-top: 28px;
    gap: 8px;
  }

  .error {
    margin-top: 16px;
  }
</style>
