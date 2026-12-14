# Third-party assets in the picker (plan)

Status: built (2026-12-13): server (`internal/server/packs.go`: link
catalog, lazy source download and cache), `/api/packs`, `collab-server
packs`, app client (`internal/packs`, `packsapp.go`: list/show/add, app
catalog cache, `CREDITS.md`), the Assets tab's **Download assets** mode,
and the assistant command (`collab asset packs`). Not yet seeded with real
packs (see "Seeding"). Decisions taken 2026-12-13 (see the end). This
supersedes the "free asset library" parts of `docs/library.md`, which
describes a feature that was built in 07de6c4 and then lost when 7c12a0e
gave `/api/library` to the studio's own shared library.

## Goal

Someone opens the Assets tab and, without a browser, a search engine or an
account, finds CC0 art and sound that fits their game, previews it, and
presses Add. Their assistant can do the same from the command line.

The catalog is curated by whoever runs collab-server, not harvested at
random: every pack has an author, a license and a source link, and only
clearly free licenses get in.

Not in this plan:
- Buying or downloading from itch.io, Steam, etc.
- Packs that need an account, a paid license or an API key.
- Auto-converting packs into Godot `TileSet`/`SpriteFrames` resources.

## What exists today

| Piece | State |
|---|---|
| `internal/server/packs.go` + `GET /api/packs/*` | Built; catalog JSON, lazy source download, server cache |
| `collab-server packs add, list, warm, remove` | Built |
| `internal/packs` + `packsapp.go` | Built: list/show/add, app-side catalog cache, `CREDITS.md` |
| `collab asset packs list/show/add` | Built |
| `docs/library.md` | Now covers only the studio library |
| Studio library (`/api/library`) | Built and working; member-made assets only |
| Assets tab | Third mode: **Third-party assets**, next to Made and Studio library |

Third-party packs have their own route and their own tab. They do not share
`/api/library` with what members publish.

## Shape

```
Assets tab "Third-party assets" ──► collab.exe ──GET /api/packs/*──► collab-server
                                       │  (forge token as auth)      (data/packs/<id>.json:
                                       ▼                              links, manifest, preview)
                            assets/.../<name>/ + library.json        │
                            + CREDITS.md entry                       ▼
                                                     first Add: download + verify + cache
                                                     cache/<id>/  (then served from here)

assistant ──"$COLLAB_APP" asset packs ...──┘
```

The catalog is text. The pack files stay with their publisher until someone
first adds the pack; then collab-server downloads the archive once, checks
it against the catalog's hash, keeps only the listed files, and serves the
cache from then on. The app caches the catalog index separately, so the tab
opens instantly and still lists packs when the server is down.

There is no copy of a pack in this repo and no upload route.

## Catalog model

One catalog entry per pack, as a JSON file:

```
<COLLAB_DATA>/packs/<id>.json     the catalog entry
<COLLAB_DATA>/packs/cache/<id>/   the files, after the first Add (disposable)
```

`<id>.json`:

```json
{
  "id": "kenney-tiny-dungeon",
  "name": "Tiny Dungeon",
  "kind": "tiles",
  "author": "Kenney",
  "license": "CC0-1.0",
  "source": "https://kenney.nl/assets/tiny-dungeon",
  "archive": "https://kenney.nl/media/pages/assets/tiny-dungeon/…/kenney_tiny-dungeon.zip",
  "sha256": "…",
  "archive_prefix": "kenney_tiny_dungeon/",
  "description": "16x16 dungeon tiles, characters and props.",
  "tags": ["dungeon", "16x16", "roguelike"],
  "added": "2026-12-13",
  "files": [
    {"path": "Tiles/grass.png", "size": 1234},
    {"path": "LICENSE.txt", "size": 456}
  ],
  "thumb": "iVBORw0KGgo…"
}
```

Rules:
- `id`: lowercase letters, digits, `-`, `_`; the file name.
- `kind`: `tiles`, `sprites`, `ui`, `sfx`, `music`. Each maps to a default
  game folder: `assets/art/tiles`, `assets/art/characters`,
  `assets/art/ui`, `assets/audio/sfx`, `assets/audio/music`.
  A pack that mixes kinds is split into several entries (e.g. a Kenney
  bundle becomes `kenney-rpg-audio-sfx` and `kenney-rpg-audio-music`).
- `license` is required and checked against an allowlist: `CC0-1.0`,
  `CC-BY-3.0`, `CC-BY-4.0`, `OGA-BY-3.0`, `MIT`. Anything else is refused
  with a sentence saying why.
- `source` is the pack's page (for credit); `author` is required too.
- `archive` is the direct zip URL; `sha256` is the hash of that zip. They
  are what the server downloads and verifies.
- `archive_prefix` is optional: a folder inside the zip to strip. Without
  it, `files[].path` must be the path inside the zip.
- `files` is the exact list to keep and copy into a game. Each `size` must
  match the file in the archive; the server refuses a source that changed
  shape. Extra files in the archive are ignored, not cached, not added.
- `thumb` is a small preview (base64 PNG, under 64 KB). It is shown in the
  grid; the full pack is not fetched to show it.
- Allowed file types: `.png`, `.wav`, `.ogg`, `.mp3`, `.txt`, `.md`.
  Fonts and source files (`.aseprite`, `.tsx`, `.svg`, `.json`) stay out.
- Limits: 200 files and 64 MB of kept files per pack; the zip itself may
  be up to 128 MB.
- Keep the publisher's license file as one of `files` (usually
  `LICENSE.txt`): it is copied with the pack when someone adds it.

## Server

Config: the catalog lives in `$COLLAB_DATA/packs`, or in `$COLLAB_PACKS`
when that is set, next to the studio library. Always on, like the studio
library: it only needs outbound HTTP to the publishers, so it works with
art generation off. No new credential.

Routes, guarded by the same forge-token member check as `/api/library`:

| Route | Returns |
|---|---|
| `GET /api/packs?q=&tag=&since=` | `{version, packs:[…]}`, or `{version, unchanged:true}` when `since` is current |
| `GET /api/packs/{id}` | the catalog entry with `files:[{path,size}]` |
| `GET /api/packs/{id}/files/{path}` | one file, fetching and caching the pack first if needed |

- `version` is a short hash of every catalog entry; the app refetches only
  when it changes.
- `thumb` is the entry's preview as base64; no pack download is needed for
  the grid.
- The file route refuses `..`, absolute paths and anything not in the
  entry's `files`; `library.json` and other metadata names are never in it.
- The first request for a file downloads the archive, checks `sha256`,
  extracts only `files` (after `archive_prefix`), checks each size, and
  caches under `packs/cache/<id>/`. Later requests come from the cache.
- A source that changed (hash or file size), is unreachable, or no longer
  contains a file is an error with a plain sentence: the app shows it and
  whoever runs the server updates the entry.
- Deleting `packs/cache/` is safe: the next Add downloads again. The
  catalog files are the part to back up.
- Scanning is lazy and re-reads the folder when it changes, so entries added
  while the server runs appear without a restart. A broken entry is skipped,
  not fatal.

Admin commands, next to `invite` and `assets`:

```sh
collab-server packs inspect <pack.zip> --id ID --name NAME --kind KIND \
  --author ... --license ... --source URL --archive URL \
  [--prefix FOLDER] [--preview file.png] [--preview-entry path/in.zip] \
  [--description ...] [--tags a,b] > <id>.json
collab-server packs add <pack.json> [--replace]   # add the catalog entry
collab-server packs add -                         # …from stdin
collab-server packs list                          # catalog, with CACHED
collab-server packs warm <id>                     # download and cache it now
collab-server packs remove <id>                   # entry and cache
```

`inspect` hashes the zip, strips `--prefix`, keeps the file types above,
picks a preview, and prints the entry; it warns when the files exceed the
limits so they can be trimmed. It does not keep the zip. `add` writes
`<id>.json` atomically; it does not fetch the pack. `--replace` updates an
entry, and drops the cache when the archive hash changed. `warm` is
optional: it fills the cache during setup so the first member's Add is
instant, and it proves the link and hash work. `list` shows whether each
pack is cached.

## App and window

The Go side (`packsapp.go`, `internal/packs`): `PacksList`, `PacksShow`,
`PacksAdd`. `PacksAdd` asks collab-server for each file in the manifest;
the server fetches the archive on the first request and serves the cache
after that, so the first Add of a pack can take a few seconds. The app
streams the files into a temp folder under the game, then renames it into
place — no whole pack held in memory. It writes:

- `library.json` next to the files: pack id, name, author, license, source,
  files, added, the same way the old free library did.
- one line in `CREDITS.md`: `- Tiny Dungeon — Kenney — CC0-1.0 — https://…`.
  It creates the file with a `## Free assets` heading if missing, and does
  nothing if that source is already credited.

The whole pack is added in one go; there is no per-file picker in v1.
The app never talks to the publisher directly and never stores the archive:
that is the server's cache.

Collisions follow the studio library: refuse an existing folder unless
"Replace" is ticked; a previous add of the same pack counts as a collision.

App cache: `%AppData%/collab/packs.json`, one file with the version,
metadata and previews. `PacksList` sends the cached version as `?since=`;
when the server still has it, only `{version, unchanged:true}` comes back
and the cached packs are used. When the server is unreachable, the tab
shows the last copy with "from the last time collab phoned home" and Add is
disabled until it can reach the server (cached files for offline add are
v2).

### Assets tab

A third mode next to the existing two:

```
[ Made in this game ] [ Studio library ] [ Third-party assets ]
```

- Grid of pack tiles: preview, name, kind, author, size. Tiles are the same
  component as the studio library, so the tab feels familiar.
- Filter row: search (name, description, tags, author) and a kind select
  (`Tiles`, `Sprites`, `UI`, `Sound`, `Music`). Tags show on the pack's
  detail.
- Pack detail: preview, description, tags, author, license, source, file
  list with sizes and a count, then "Add to the game" with folder and name
  fields defaulting to the kind's folder and the pack id.
- After adding: "Added to the game at … · credit is in `CREDITS.md`". A
  failed add that says the folder exists offers "Replace what's there".
- Empty and error states in plain words: no packs curated yet, server has
  no pack catalog, offline and showing the last copy. Adding stays
  disabled offline because the files are not cached.
- The left-hand generation form gives way to the browse tabs while either
  library is open.

## Assistant

The same catalog, so the assistant never sends someone hunting either:

```sh
"$COLLAB_APP" asset packs                      # every pack, one line each
"$COLLAB_APP" asset packs dungeon              # search names, tags, descriptions
"$COLLAB_APP" asset packs --tag tiles
"$COLLAB_APP" asset packs show <id>            # files, license, source
"$COLLAB_APP" asset packs add <id> [--into assets/art/tiles] [--name n] [--force]
```

`add` has the server fetch the pack if it isn't cached yet, writes
`library.json` and the `CREDITS.md` line, and prints where it went. Exit
code 2 means the server has no pack catalog, so the assistant says so once
and carries on.

House rules (template `AGENTS.md` and the collab skill):
- check the packs before generating art or telling the person to find art
  themselves;
- prefer a pack that fits the game's art style;
- credit every pack in `CREDITS.md` even when the license does not require
  it (the launcher writes the line; don't duplicate it);
- copy what the game uses; do not edit the pack's files in place.

## Seeding the catalog

The catalog is only useful if it is seeded. Proposed v1, all CC0 or
CC-BY, ~40–60 MB total and trimmed of duplicate formats and unneeded
samples:

| Pack | Kind | License |
|---|---|---|
| Kenney Tiny Dungeon | tiles | CC0 |
| Kenney Tiny Town | tiles | CC0 |
| Kenney 1-Bit Pack | tiles | CC0 |
| Kenney RPG Urban | tiles | CC0 |
| Kenney UI Pack | ui | CC0 |
| Kenney Input Prompts | ui | CC0 |
| Kenney RPG Audio (split sfx/music) | sfx, music | CC0 |
| Kenney Interface Sounds | sfx | CC0 |
| Kenney Music Jingles | music | CC0 |
| A CC0 OpenGameArt sprite pack (TBD) | sprites | CC0 |

Curation checklist for each pack:
1. Open the source page and confirm the license text and author.
2. Download the zip to a temp folder for inspection only; keep the direct
   archive URL and its `sha256`. Do not keep the download.
3. Note any folder inside the zip to strip (`archive_prefix`, e.g.
   `kenney_tiny_dungeon/`).
4. Choose at most 200 files, 64 MB, of the types listed above. Keep the
   publisher's `LICENSE.txt`. `packs inspect` lists every allowed file and
   warns when it is over the limits; trim its `files` list if needed.
5. Make a small preview from the pack's own art (base64 PNG, ≤64 KB):
   `--preview` takes a local file, `--preview-entry` a path inside the zip,
   and without either the first small PNG is used.
6. Build the entry and add it:

   ```sh
   collab-server packs inspect pack.zip --id <id> --name "Name" --kind tiles \
     --author ... --license CC0-1.0 --source URL --archive URL \
     --prefix root/ > <id>.json
   collab-server packs add <id>.json
   ```
7. Optionally run `collab-server packs warm <id>`: it proves the link and
   hash work and makes everyone's first Add instant. The cache it creates is
   disposable.
8. Delete the temp download and look at the pack in the picker.

A local file path is not accepted for `archive`: the link must stay
reachable for members whose first Add happens later. If the publisher
changes the zip, its hash stops matching and the server refuses it until
the entry is refreshed.

The catalog JSON lives on the server; the repo holds only the tools and
this doc. `deploy/README.md` lists `packs/*.json` for backups and the cache
as disposable.

## Failure behaviour

- Server has no packs: one sentence in the tab, Add disabled, assistant
  exit 2. Never a wall of errors.
- Offline with a cached app index: show the cached catalog, marked as a
  last copy; adding waits for the server.
- First Add and the publisher is unreachable: one sentence naming what
  failed; the game is untouched and the rest of the catalog still works.
- The archive changed, or a file is missing or a different size: the server
  refuses it and says the catalog needs refreshing; a stale cache is not
  served.
- Cache deleted: the next Add downloads it again. The catalog is unaffected.
- Disk full or permission denied while fetching or adding: the temp folder
  is removed and the game/catalog is left as it was.
- Pack removed while browsing: one "that pack is gone; refresh" message.
- Bad catalog entry: skipped, the rest of the catalog still works.

## Tests

- Server: catalog read/version, list/search/tag, path traversal, license
  allowlist, add/replace/remove, archive hash and size checks, cache reuse,
  and `warm`.
- App: list/show/add against a fake server, collision + overwrite, credit
  file written once, cache kept when the server fails.
- Frontend/e2e: a fake server serves a two-file pack; open Third-party
  assets, search it, add it, assert the files and `library.json` in the
  game and the line in `CREDITS.md`.

## Work list

1. **Pack store** — done (2026-12-13): `internal/server/packs.go`, now a
   link catalog (`packs/<id>.json`) with a lazy download cache; license and
   archive validation, version stamp and previews; tests in
   `packs_test.go`. `internal/library` removed; `docs/library.md` rewritten
   for the studio library.
2. **Server CLI** — done (2026-12-13): `collab-server packs add|list|warm|remove`,
   `--packs` / `COLLAB_PACKS`, Caddy route and deploy notes.
3. **App client** — done (2026-12-13): `internal/packs` and
   `packsapp.go` (`PacksList`, `PacksShow`, `PacksAdd`), the `?since=`
   cache, `library.json` and `CREDITS.md`; tests.
4. **Third-party assets mode** — done (2026-12-13): third tab, grid,
   search/kind filters, detail, whole-pack add, cached-catalog banner, and
   the generation form hides in browse modes. App tests cover list/show/
   add/cache; no separate UI e2e yet.
5. **Assistant** — done (2026-12-13): `asset packs` commands; template
   `AGENTS.md` and the collab skill updated; this doc kept current.
6. **Seed** — build the catalog entries (`<id>.json` with archive links,
   hashes and manifests), add them, verify with `warm`; keep the cache
   disposable and the catalog in backups.
7. **Polish (later)** — per-file picker, download progress, cached files
   for offline add, font packs, "more like this" tags.

## Decided (2026-12-13)

1. **Links + a server cache.** The catalog is text: archive URL, hash, file
   manifest and preview. collab-server downloads a pack on its first Add and
   keeps the extracted files as a cache; the app caches only the catalog
   index. No packs are bundled in the binary and none are in the repo.
2. **Add credits automatically.** It writes `library.json` and one line
   in `CREDITS.md`, once per source.
3. **Whole pack in v1.** The per-file checklist waits for a real need.
4. **Tab label: "Download assets".** First "Third-party assets"; renamed
   on 2026-12-13, when the tab became just **Generate assets** and
   **Download assets** and the Studio library mode left the window.
   "Free" stays in the license and permission rules.

Still open: seeding the catalog with real packs (the CC0 sprite pack for
the starter set is TBD).
