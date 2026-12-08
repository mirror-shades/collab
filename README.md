# collab

A tiny launcher (and one small server) that lets people with no programming
experience work on a game together. The friends never touch git, a game
engine, or code: they talk to an AI coding assistant, and the launcher
handles everything around it.

```
friend's PC                                 server
┌─────────────────────────┐                ┌────────────────────────────┐
│ collab.exe              │  POST /api/join│ collab-server              │
│  - join with an invite  │ ──────────────►│  - redeems single-use invite│
│  - clone / update       │                │  - creates forge account   │
│  - claim tasks          │                │  - returns a token         │
│  - open the assistant   │                └────────────────────────────┘
│  - submit + merge       │
└─────────────────────────┘                ┌────────────────────────────┐
                                           │ Forgejo (git + LFS + PRs)   │
                                           │ Forgejo issues (task board) │
                                           └────────────────────────────┘
```

## What's in the box

```
main.go                     the launcher
desktop/                    the desktop window (Wails + Svelte)
internal/config             settings in %AppData%\collab
internal/tasks              task board (Forgejo issues or local JSON)
internal/game               git, Godot install/run, assistant launch
internal/join               the /api/join client
internal/forge             minimal Forgejo API client (PR + merge)
internal/server             the join endpoint, invite store, forge client
internal/ui                 prompts and terminal output
cmd/collab-server           the server binary
templates/game              AGENTS.md (+ CLAUDE.md), GAME.md, .gitignore, .gitattributes
docs/join-api.md            the join contract
```

## Build

Needs Go 1.26+ (the toolchain downloads automatically) and git. Godot is
downloaded automatically when missing.

```sh
go build -o collab.exe .
go build -o collab-server.exe ./cmd/collab-server
```

Desktop app (Wails + Svelte), one double-clickable `dist\collab.exe`:

```powershell
.\build.ps1             # build it
.\build.ps1 -Shortcut   # build it and put a shortcut on your desktop
```

The exe has no console window and carries its own icon
(`desktop/build/app.rc`, compiled into `desktop/rsrc_windows_amd64.syso`).
Send that one file to friends: on first run, Setup asks their name, checks
for Git (and installs it with winget if missing), and offers a desktop
shortcut.

Tests:

```sh
go test ./...
```

## Quick start

**On the server**, create an invite and run the join endpoint:

```sh
collab-server invite --public-url https://git.example.com
collab-server serve \
  --public-url https://git.example.com \
  --org games \
  --admin-token <forge-admin-token>
```

**On a friend's machine**, send them the invite link:

```sh
collab join https://git.example.com/join/abc123
```

That asks for a name, makes an account on the server, stores git
credentials, and lets you pick a game to download. Every game in the
server's organization is open to everyone who joined. Then:

```sh
collab init        # AGENTS.md + .gitignore + git repo
collab tasks --new "the jump feels floaty"
collab dev         # claim a task, open the assistant
collab play        # run the game
collab submit      # push the branch, open a PR, merge it
```

After `join`, running `collab` with no arguments opens the menu.

## Commands

| Command | What it does |
|---|---|
| `collab` | menu (setup on first run) |
| `collab join <code\|link>` | create the account, clone the game |
| `collab init` | copy templates, start version control |
| `collab setup` | name, folder, assistant, engine, task source |
| `collab update` | fetch, stash if needed, fast-forward |
| `collab play` | run the game (installs Godot if needed) |
| `collab tasks [--new "idea"]` | list or add tasks |
| `collab dev` | claim a task and open the assistant |
| `collab submit` | push, open PR, merge, mark the task done |
| `collab status` | current setup |

`collab-server invite` and `collab-server serve` are the server side.

## The task board

The game repository's issue tracker on Forgejo. Each issue is a task:

```
number      id
title       title
state       open / closed (done)
assignees   claimed_by
body        notes
comments    discussion
```

The launcher reads and writes issues with the token from the join flow, so
friends never open the forge. Without a forge configured (e.g. tests or an
offline machine) tasks fall back to a local `tasks.json`.

## Version control

- Forgejo hosts the repo, LFS assets, locks, and pull requests.
- Friends never log in: the invite flow provisions an account and token,
  and the launcher gives the token to git's credential helper.
- The assistant follows `AGENTS.md` (claim, branch, LFS lock, headless
  checks, commit trailers with credits, merge rules and conflict rules).

## Status

- Launcher, join server, forge client, templates, docs and the Wails
  window: done.
- The window has three screens:
  - **Setup**: your name, the assistant (Claude Code, Codex, OpenCode or your
    own command), a dev folder and, optionally, the invite link to your
    group's server; installs Git if missing; desktop shortcut.
  - **Projects**: once joined, every game on the server (click one that is
    not downloaded yet to download it), plus the games in the dev folder.
    "Start a new game" creates the repository on the server with the
    templates as its first commit; without a server it stays local. The
    invite is to the server, not to one game: join once, see everything.
  - **Project**: PLAY runs the game in Godot (downloading it if needed).
    BUILD opens the assistant in the game folder, claiming the selected task
    first, and installs the assistant the first time if it is missing.
    SUBMIT uploads the branch, opens and merges the pull request, and marks
    the task done (like `collab submit`). Task
    cards with their notes and comments sit on the left. The right side
    shows sync status, checked every minute, and either the selected task or
    the recent commit history.
- `desktop/app_test.go` covers the backend without a GUI. The UI was clicked
  through against a mocked backend; BUILD/PLAY have not been run in the real
  window yet.
- Everything the CLI does is in the window; the CLI is still there for
  scripting. Joining, listing, downloading, creating games and SUBMIT are
  tested against fake servers only, not yet against a real Forgejo.
- The task board, SUBMIT and update checks follow the open game: its repo
  is read from the folder's `origin` remote.
