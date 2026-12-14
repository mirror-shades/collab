# Studio asset library

Status: built: server (`internal/server/library.go`), app
(`libraryapp.go`, `internal/art/library.go`), assistant (`librarycmd.go`)
and the Assets tab's "Studio library" mode (`frontend/src/Assets.svelte`).
Third-party packs are a separate catalog: see `docs/third-party-assets.md`.

## Goal

A friend makes a knight, a coin sound or a tileset in one game, shares it,
and another game can search for it and add it with one click. Nothing is
downloaded by hand and there is no account anywhere: the studio server
keeps one copy and every member can read it.

## Shape

```
assistant ──"$COLLAB_APP" asset library ...──► collab.exe ──/api/library──► collab-server
                                                   │  (forge token as auth)   (holds the files)
                                                   ▼
                                        assets/... (copied into the game)
```

## Server

- Files live in `data/library/<id>/`, one folder per entry, next to an
  `item.json` with its kind, name, description, settings, author, member,
  game and creation time.
- `COLLAB_DATA` sets where `data/` is; the library is always on, since it
  only stores and hands back files (art generation may be off).
- Auth is `Authorization: token <forge token>`, the same member check as
  art generation. No new credential.

### Endpoints

| Endpoint | Does |
|---|---|
| `GET /api/library?q=&kind=` | search entries (metadata plus a small preview picture) |
| `GET /api/library/{id}` | one entry with its files |
| `POST /api/library` | share an entry |
| `DELETE /api/library/{id}` | remove an entry (the member who shared it only) |

## Search

`GET /api/library` takes two optional parameters:

- `q` searches words across the name, kind, description, author, game,
  settings values and file names. It is case- and punctuation-insensitive
  (`Top-Down` is `top down`), and **every word must match somewhere**, so
  more words narrow the result.
- `kind` is one of `image`, `character`, `animate`, `tileset`, `sound`,
  `music`, `voice`.

Results are ranked, not just filtered: an exact name match comes before a
name prefix, then a word in the name, a kind, the description, the author or
game, and finally a setting or file name. Ties are newest first. With no
`q`, everything is newest first.

A search longer than 200 characters, or an unknown `kind`, is a 400 with a
plain error. The server only reads previews for entries that matched.

## App and assistant

In the game folder:

```sh
"$COLLAB_APP" asset library list                        # everything, newest first
"$COLLAB_APP" asset library list --search "knight"       # ranked matches
"$COLLAB_APP" asset library list --kind tiles --search "grass"
"$COLLAB_APP" asset library show <id>
"$COLLAB_APP" asset library add <id> <folder> [name] [--replace]
"$COLLAB_APP" asset library publish <draft> [--name N]
"$COLLAB_APP" asset library remove <id>
```

`add` copies the entry into the game: one file as `<folder>/<name>.<ext>`,
several as `<folder>/<name>/` with an `asset.json`. It refuses an existing
target unless `--replace`. `publish` shares one of this game's ready drafts;
`remove` only works for the member who shared it.

The Assets tab's "Studio library" mode has the same search box and kind
filter (debounced, server-side), a preview grid, and Add/Remove.

## House rules

AGENTS.md tells the assistant to use the studio library before generating
new art when something fits, to keep the attribution in `asset.json`, and
not to edit shared files in place.

## Later

- Editing a shared entry (rename, description) without re-sharing.
- Per-kind default folders remembered from the last add.
- Seeing who used an entry and in which games.
