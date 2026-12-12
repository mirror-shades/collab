# Free asset library

Status: built: server (`internal/server/library.go`, `collab-server library`),
app client (`internal/library`) and the assistant command
(`collab asset library`). House rules in AGENTS.md ("Free asset packs").
Not built: a Library panel in the window (see "Later").

## Goal

A friend asks their assistant for "some platformer tiles" or "a coin
sound", and the assistant pulls a free pack from the studio server into
the game: files in the right place, license and author recorded, nothing
to download by hand and no account anywhere.

The packs are free assets the studio collects (Kenney, OpenGameArt,
itch.io CC0 packs, ...). The server keeps one copy, and every member can
read it.

## Shape

```
assistant ──"$COLLAB_APP" asset library ...──► collab.exe ──GET /api/library/*──► collab-server
                                                     │  (forge token as auth)      (holds the packs,
                                                     ▼                              serves the files)
                                          assets/library/<pack>/  (+ library.json with the credit)
```

## Server

### Config

`COLLAB_LIBRARY` (or `--library`) is the folder of packs; it defaults to
`$COLLAB_DATA/library`. The library is always on: it has no API key.

### A pack on disk

```
<library>/<id>/
  pack.json        name, author, license, source, description, tags, added
  tiles/grass.png  the files, as they came
  ...
```

`pack.json` is written by `collab-server library add`; the file list is
indexed from the folder, so dropping files in by hand also works (but
`pack.json` must exist). The folder name is the pack id: lowercase
letters, digits, `-` and `_`.

The server rescans when the library folder changes, so packs added while
it runs show up without a restart.

### Auth

`Authorization: token <forge token>`, the token the app already has. The
server resolves it with Forgejo `GET /api/v1/user` and checks the member
is in the org, exactly like art generation. No new credential.

### Endpoints

| Endpoint | Returns |
|---|---|
| `GET /api/library?q=&tag=` | `{packs:[{id,name,author,license,source,description,tags,file_count,bytes}]}` |
| `GET /api/library/{id}` | the pack with `files:[{path,size}]` |
| `GET /api/library/{id}/files/{path}` | one file, byte for byte |

- Read only: nothing under `/api/` changes the library.
- The file route refuses any path that leaves the pack folder, including
  encoded `..`, and never serves `pack.json`.
- Missing packs and files are 404 with a JSON `error`; a server from
  before this feature answers a plain 404, which the app reads as "no
  library".

### Adding packs (whoever runs the server)

```sh
collab-server library add <folder> --id ID --name NAME \
  [--author ...] [--license ...] [--source URL] [--description ...] \
  [--tags a,b] [--replace]
collab-server library list
collab-server library remove <id>
```

`add` copies to a temporary folder and swaps it in, so a half-copied pack
is never visible. `--replace` updates an existing id.

## App and assistant

The assistant runs these in the game folder:

```sh
"$COLLAB_APP" asset library                       # list (same as: library list)
"$COLLAB_APP" asset library knight                 # search names, tags, descriptions
"$COLLAB_APP" asset library list --tag tiles
"$COLLAB_APP" asset library get <pack>             # into assets/library/<pack>/
"$COLLAB_APP" asset library get <pack> --into assets/art/tiles --force
```

`get` downloads every file and writes `library.json` next to them with the
pack's name, author, license and source. It refuses an existing folder
unless `--force`. Exit code 2 means the server has no library (or is out
of reach for good): say so and carry on.

## House rules

AGENTS.md tells the assistant to:

- use the library before generating art when a free pack fits;
- credit every pack in `CREDITS.md`: file, author, license, link;
- keep `library.json` with the files (it is the record);
- not edit the pack's files in place; copy what the game uses.

## Later

- A Library panel in the Art tab (browse, preview, add with a click).
- Per-pack download progress and sizes in the app.
- Tags and search in the window.
