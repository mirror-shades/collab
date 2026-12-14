# Studio asset library

Status: built: server (`internal/server/library.go`), app
(`libraryapp.go`, `internal/art/library.go`), assistant (`librarycmd.go`)
and the Assets tab's "Studio library" mode. Third-party packs are a
separate catalog: see `docs/third-party-assets.md`.

## Goal

One game makes a knight, a coin sound or a grass tileset; another game
picks it from the Assets tab and has it in a click. Nothing is downloaded
by hand and nobody needs an account beyond their studio one.

## Shape

```
Assets tab / assistant ──► collab.exe ──GET|POST|DELETE /api/library*──► collab-server
                               │  (forge token as auth)                    (data/library/<id>/:
                               ▼                                           item.json + files)
                    <folder>/<name>/  + asset.json
```

## Server

- Files live in `$COLLAB_DATA/library/<id>/` with an `item.json`. The
  library is always on: it only stores and hands back files, so it works
  with art generation off and needs no key.
- Ids look like `20261213-175314-a1b2c3`; they are made by the server.
- Limits: 32 files per entry, `.png`, `.wav`, `.ogg` or `.mp3`, and the
  same 8 MB body cap as the art routes.
- A list answer carries metadata and one small preview picture; a single
  entry's answer carries the files as base64.

Routes, guarded by the same forge-token member check as `/api/assets`:

| Route | Does |
|---|---|
| `GET /api/library` | every entry, newest first, with a thumbnail |
| `GET /api/library/{id}` | one entry with its files |
| `POST /api/library` | share an entry (`kind`, `name`, `description`, `files`, ...) |
| `DELETE /api/library/{id}` | remove an entry |

Only the member who shared an entry may remove it.

## App and assistant

The window's methods are `LibraryList`, `LibraryShow`, `LibraryAdd`,
`LibraryPublish` and `LibraryRemove`; both the window and the assistant go
through the same copy helper, so they behave alike.

```sh
"$COLLAB_APP" asset library list [--kind K] [--search "words"]
"$COLLAB_APP" asset library show <id>
"$COLLAB_APP" asset library add <id> <folder> [name] [--replace]
"$COLLAB_APP" asset drafts          # this game's ready drafts
"$COLLAB_APP" asset library publish <draft> [--name N]
"$COLLAB_APP" asset library remove <id>
```

Adding one file writes `<folder>/<name>.<ext>`; adding several writes
`<folder>/<name>/` with an `asset.json` that records where they came from.
An existing destination is refused unless `--replace`.

## Window

The Assets tab has a "Studio library" mode: a grid of previews, search and
kind filters, a detail view with playback/preview, and Add to the game. A
ready draft also has "Share with the studio".

## Later

- Editing a shared entry (rename, description) without re-sharing.
- Per-kind default folders remembered from the last add.
- Seeing who used an entry and in which games.
