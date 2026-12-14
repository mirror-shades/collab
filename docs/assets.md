# Generated assets (Pixel Lab) — draft

Status: built: server (`internal/pixellab`, `internal/server/assets.go`,
`collab-assets report`), app (`assetcmd.go`, `internal/art`), the Assets
tab (`artapp.go`, `frontend/src/Assets.svelte`), the shared library
(`internal/server/library.go`, `libraryapp.go`, `librarycmd.go`) and
house rules (AGENTS.md "Making art", GAME.md "Art style"). Not yet tried
against the live Pixel Lab API.

Decided (2026-12-09): one studio Pixel Lab token, held by collab-server.
Friends never get or enter a Pixel Lab token.

Sound (2026-12-09): sound effects, music and voices come from fal.ai the
same way: one studio `FAL_KEY` on collab-server (`internal/fal`,
`internal/server/sounds.go`), the routes `/api/assets/sound`, `music` and
`voice`, the same job store and spend ledger, and `collab asset sound |
music | voice` plus Sound, Music and Voice in the Art tab. Models:
Sonilo v1.1 sound effects, ACE-Step music, Kokoro voices. fal.ai reports
no cost per request, so the ledger records each model's list price for
what was asked. Not yet tried against the live fal.ai API.

## Goal

A friend asks their assistant for "a knight that can walk in eight
directions" or "grass-to-water tiles", and a few minutes later the art is
in the game, committed and ready to SUBMIT. Nobody signs up for Pixel Lab,
handles an API key, or opens an image editor.

## Shape

```
assistant ──"$COLLAB_APP" asset ...──► collab.exe ──POST /api/assets/*──► collab-server ──► api.pixellab.ai/v2
                                          │  (forge token as auth)          (holds the Pixel Lab key,
                                          ▼                                  job log, spend ledger)
                               assets/generated/<kind>/<name>/  (PNG in LFS + asset.json)
```

Three pieces, in build order:

1. **Server proxy** (`internal/server`, `internal/pixellab`): the studio's
   one Pixel Lab token lives in `collab-server.env`, never on friends' PCs.
2. **CLI for the assistant** (`assistant.go`): `asset` subcommands next to
   `task`, the same way the assistant already reaches the board.
3. **House rules** (`templates/game/AGENTS.md`, `GAME.md`): when to
   generate, how to keep a consistent style, where files go.

An Assets panel in the window (browse, preview, regenerate) is a later,
optional step; see "Later".

## 1. Server

### Why the server, not the client

- The key is a spending key. On each PC it can be copied out of
  `%AppData%` or printed by an assistant; on the server it can't.
- One account, one bill, and one place that records who spent what.
- Matches how the app already works: invite first, server-side trust.

### Config

`collab-server.env` gains:

| Var | Meaning |
|---|---|
| `PIXELLAB_TOKEN` | the studio's API token; assets are off when empty |

`deploy/collab-server.env.example` and `deploy/README.md` document them.

### Auth

Requests carry `Authorization: token <forge token>` (what the app already
has). The server resolves it with Forgejo `GET /api/v1/user` (cache for a
few minutes) and checks the user is in the org. No new credential.

### Endpoints

All JSON; the server validates and narrows inputs instead of passing
Pixel Lab's full schema through.

| Endpoint | Pixel Lab call | Returns |
|---|---|---|
| `GET  /api/assets/status` | `GET /balance` | enabled? |
| `POST /api/assets/image` | `POST /create-image-pixen` (sync) or `/generate-image-v2` with `"quality":"best"` (async) | `{job}` or `{images}` |
| `POST /api/assets/character` | `POST /create-character-v3` | `{job, character_id}` |
| `POST /api/assets/animate` | `POST /animate-with-text-v3` | `{job}` |
| `POST /api/assets/tileset` | `POST /create-tileset` | `{job, tileset_id}` |
| `POST /api/assets/unzoom` | `POST /unzoom` (sync) | `{image}` |
| `GET  /api/assets/jobs/{id}` | `GET /background-jobs/{id}`, then `GET /characters/{id}` or `/tilesets/{id}` when done | `{status, images[], usage}` |
| `DELETE /api/assets/jobs/{id}` | `DELETE /background-jobs/{id}` | |

Rules the server enforces:

- **Ownership**: a job id is only readable by the member who started it
  (keep a small `jobs.json` or SQLite table: id, member, kind, started,
  usd). Pixel Lab sees one account, so this is the only thing stopping one
  member polling another's jobs.
- **Normalised results**: the server turns every finished job into
  `images: [{name, png_base64}]` (strip any `data:` prefix; download
  character `rotation_urls` server-side) so the client has one shape.
- **Errors mapped** to plain words: 402 out of credits, 422 bad request
  (with Pixel Lab's `detail` message), 429/529 busy, try again.
- Body size limit raised for these routes only (reference images are
  base64, up to ~2 MB).

### Spend ledger (private)

The server keeps a record of what each member has spent, for the studio
admin only. It is not shown to other members, in the app, or through any
`/api/` route.

- **File**: `spend.jsonl` next to the invite store, append-only, one line
  per charge:
  `{"time","member","kind","job_id","game","description","usd","generations"}`.
  Plain text, so it survives bugs in the job store and can be opened by
  hand. Mode 0600, owned by the service user.
- **When a line is written**: sync calls (`image` fast, `unzoom`) once the
  response arrives; async jobs once they reach `completed` or `failed`,
  using the job's final `usage` (or the submit response's `usage` if the
  job has none). A job that is never polled to the end is settled by a
  sweep on startup and every few minutes, so nothing goes unrecorded.
  Failed jobs are logged with what Pixel Lab actually charged, even `0`.
- **Units**: Pixel Lab reports `usage` either as `usd` or as
  `generations` (subscription). Store both as given; the report sums each
  separately rather than inventing an exchange rate.
- **`game`**: the CLI sends the repository name, so spend can also be
  split per game.
- **Report**: an admin command on the server, not an endpoint:

  ```sh
  collab-assets report                 # per member: all time, this month, today
  collab-assets report --since 2026-12-01 --member sam
  collab-assets report --by game
  collab-assets report --csv > spend.csv
  ```

- **What members see**: nothing from the ledger. No per-member budgets
  or job limits; Pixel Lab's own 402 (studio out of credits) is the only
  stop.
- Backups: `deploy/README.md` lists `spend.jsonl` with the invite store as
  files worth backing up.

### Pixel Lab client

`internal/pixellab`: small typed client, one func per endpoint above plus
`Job(id)` and `Balance()`. Decode `last_response` as `map[string]any` and
pick out images per kind, since its shape differs per endpoint. Tests use
an `httptest` fake, like `internal/forge`.

Unverified details to pin down against the live API before coding the
decoders: `generate-image-v2` and `create-tileset` result shapes, whether
`create-tileset` returns 200 or 202, and the size rules for
`create-image-pixen` (the docs disagree between 768 px sides and a 512×512
area).

## 2. CLI for the assistant

In `assistant.go`, alongside `task`. Uses the forge token from config, so
it works with or without `COLLAB_TASK`.

```sh
"$COLLAB_APP" asset status
"$COLLAB_APP" asset image     <name> "description" --size 32x32 [--view side] [--no-bg] [--best]
"$COLLAB_APP" asset character <name> "description" [--size 64] [--dirs 8] [--view low-top-down] [--ref path.png]
"$COLLAB_APP" asset animate   <name> --from path.png "action" [--frames 8]
"$COLLAB_APP" asset tileset   <name> "lower" "upper" [--tile 16] [--view high-top-down]
"$COLLAB_APP" asset unzoom    in.png out.png
```

Behaviour:

- Blocks until done, printing a line every ~10 s ("still working… 40s"),
  so the assistant gets one result. Ctrl-C cancels the job.
- Writes to `assets/generated/<kind>/<name>/`: the PNGs (frames numbered,
  characters by direction: `south.png`, `south-east.png`, …) plus
  `asset.json` with the command, description, seed, size, Pixel Lab ids
  (`character_id`, `tileset_id`) and cost. That makes "same knight, but
  red" and animating an existing character reproducible.
- `--ref` images go through `unzoom` automatically when they look
  upscaled (sides > 256 or a detected zoom factor > 1).
- Refuses to overwrite an existing `<name>` unless `--replace`.
- Prints the files written and the cost, nothing else, so it reads well in
  the assistant's transcript.
- Exit codes: 0 ok, 1 failed, 2 out of credits/disabled (so the assistant stops
  retrying).

PNG is already in `.gitattributes` as LFS + lockable, so generated art
commits and SUBMITs like any other asset. `asset.json` is plain text.

## 3. House rules

### GAME.md: an "Art style" section

The template gains:

```md
## Art style
- Sprite size: 32×32 (characters 64×64)
- View: side / low top-down / high top-down
- Outline: single color black outline
- Detail: medium detail
- Palette notes:
```

The first time someone generates art, the assistant fills this in with
them (a design question, not a technical one). Every later `asset` call
uses these values, so art from different friends matches.

### AGENTS.md: a "Making art" section

- Generate art only when the person asks for it or agrees; say roughly
  what it costs and how long it takes before characters and animations.
- Ask before more than a few generations in one go.
- Use `GAME.md`'s Art style for size, view, outline and detail.
- Show the result by wiring it into the game and asking them to press
  PLAY; regenerate with a changed description rather than hand-editing.
- Pixel art needs nearest filtering: set
  `rendering/textures/canvas_textures/default_texture_filter` to Nearest
  once per project.
- Commit generated files with the task trailer like any other work.
- If `asset` says the studio is out of credits or art is off, tell the person in
  one sentence and carry on with placeholder art.

## Shared library

The Assets tab also has the studio's shared library: art and sound one
game shared, which anyone can add to another game.

- **Server** (`internal/server/library.go`): files in
  `data/library/<id>/` with an `item.json`; always on, since it only
  stores files. Routes `/api/library`: `GET` searches (metadata plus a small
  preview picture; `?q=` words, `?kind=`), `GET /{id}` one entry with its files, `POST` shares,
  `DELETE /{id}` removes. The same forge-token member check as `/api/assets`
  guards them; only the member who shared an entry can remove it.
- **App** (`libraryapp.go`, `internal/art/library.go`): the window's
  methods (`LibraryList`, `LibraryShow`, `LibraryAdd`, `LibraryPublish`,
  `LibraryRemove`) and the shared helpers both the window and the
  assistant use.
- **Assistant** (`librarycmd.go`): `asset library list [--kind K]
  [--search "words"]`, `show <id>`, `add <id> <folder> [name]
  [--replace]`, `publish <draft> [--name N]`, `remove <id>`. `asset
  drafts` lists this game's drafts; `publish` shares one.
- **Window**: none. The Assets tab's "Studio library" mode and a ready
  draft's "Share with the studio" button were taken out on 2026-12-13;
  the tab is now **Generate assets** and **Download assets**.
- **Third-party packs**: a separate catalog and tab, see
  `docs/third-party-assets.md`.

## Later

- **Today's spend** in the Assets tab (the ledger is admin-only for now).
- **Character animations by name** (`asset animate --character knight
  walk`) using Pixel Lab's stored character instead of a first frame.
- Godot import helpers: generate `SpriteFrames` `.tres` from a character
  folder, and a `TileSet` from a Wang tileset.

## Work list

1. `internal/pixellab` client + fake-server tests.
2. Server: config, forge-token auth, job store, spend ledger + sweep,
   the eight routes, `collab-assets report`;
   `server_test.go` cases for ownership, ledger and error mapping.
3. Deploy: env vars, Caddy body size for `/api/assets/*`, README.
4. App: `asset` subcommands, polling, file layout, `asset.json`; tests
   against a fake collab-server.
5. Templates: GAME.md Art style, AGENTS.md Making art; bump
   `templates_test.go`.
6. e2e: one image job through a stubbed Pixel Lab behind the real server.
7. README: mention assets and the new env vars.
