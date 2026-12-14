# collab

A desktop app (and one small server) that lets people with no programming
experience work on a game together. The friends never touch git, a game
engine, or code: they talk to an AI coding assistant, and the app handles
everything around it.

```
friend's PC                                 server
┌─────────────────────────┐                ┌────────────────────────────┐
│ collab.exe              │  POST /api/join│ collab-server              │
│  - join with an invite  │ ──────────────►│  - redeems single-use invite│
│  - clone / update       │                │  - creates forge account   │
│  - assign yourself      │                │  - returns a token         │
│  - open the assistant   │                └────────────────────────────┘
│  - submit + merge       │
└─────────────────────────┘                ┌────────────────────────────┐
                                           │ Forgejo (git + LFS + PRs)   │
                                           │ Forgejo issues (task board) │
                                           └────────────────────────────┘
```

## What's in the box

```
main.go, assets.go          the app's entry point (Wails) and the embedded window
internal/app                the app's Go side: window backend, actions, and
                            `collab task|asset|...` commands for the assistant
                            (documented in the collab skill)
internal/terminal           opening a terminal window (installs, the assistant)
internal/shortcut           the desktop shortcut
frontend/                   the app's window (Svelte); dist/ is embedded
build/                      icon, manifest and version info for the exe
internal/config             settings in %AppData%\collab
internal/tasks              task board (Forgejo issues or local JSON)
internal/game               git, Godot install/run, assistant launch
internal/join               the /api/join client
internal/studio             the /api/games client: rename, describe, archive
internal/art                `collab asset ...`: art from the server, saved in the game
internal/packs              third-party asset catalog client (see docs/third-party-assets.md)
internal/pixellab           Pixel Lab API client (server only; see docs/assets.md)
internal/fal                fal.ai API client: sound effects, music, voices (server only)
internal/forge             minimal Forgejo API client (PR + merge)
internal/server             the join, game-settings, shared library and third-party pack endpoints, invite store, forge client
cmd/collab-server           the server binary
templates/game              AGENTS.md (+ CLAUDE.md), the collab skill (.agents/skills/collab), GAME.md, .gitignore, .gitattributes
docs/join-api.md            the join contract
```

## Build

Needs Go 1.26+ (the toolchain downloads automatically) and Node.js. The
app is one double-clickable `dist\collab.exe` on Windows, `dist/collab.app`
on macOS (needs the Xcode command line tools) and `dist/collab` on Linux
(needs gcc and WebKitGTK's dev package, e.g. `libgtk-3-dev
libwebkit2gtk-4.1-dev`). Build on the system you are building for:

```sh
go run build.go             # build it
go run build.go -shortcut   # build it and put a shortcut on your desktop
```

The exe has no console window and carries its own icon
(`build/app.rc`, compiled into `rsrc_windows_amd64.syso`). Plain
`go build` does not work for the app: Wails needs its build tags, which
`build.go` passes, and it builds the window first.
Send that one file to friends: on first run, Setup asks their name, checks
for Git and Git LFS (and installs them with winget, Homebrew or the package
manager if missing), and offers a desktop shortcut.

### Releases

GitHub Actions (`.github/workflows/build.yml`) builds and tests all three
on every push to master and every pull request; the builds are kept as
downloads on the run's page. To release, set the version in
`build/app.rc`, then push a tag:

```sh
git tag v0.2.0
git push origin v0.2.0
```

That makes a draft release with `collab-v0.2.0-windows-x64.exe`,
`-macos-arm64.zip`, `-linux-x64.tar.gz` and `SHA256SUMS`. Check it, then
press Publish on GitHub.

Once it is published, copies of earlier releases see it when they start
and offer to update: collab downloads the file for its system, checks it
against `SHA256SUMS`, puts it in place of itself (same path, so shortcuts
keep working) and restarts (see `internal/update`). Only tag builds know
their version; anything built by hand is `dev` and never updates. collab
can only update itself where it can write: a copy in a folder the person
cannot write to points them to the download page instead.

The builds are not signed by Apple or Microsoft, so the first
run warns: on Windows choose More info, then Run anyway; on macOS open it
once, then allow it under System Settings, Privacy & Security.

The server, on the Linux VM: `bash deploy/update-server.sh` (see
`deploy/README.md`).

Tests:

```sh
go test ./...
```

End-to-end tests run the app against a real Forgejo: joining with an
invite, listing and creating games, the task board, submitting and merging
work, and refreshing the token. They need Linux (or a Linux VM or
container), because Forgejo only ships Linux binaries. `e2e/forgejo.sh`
downloads Forgejo, starts a throwaway instance on 127.0.0.1 with a site
admin, and prints the two variables the tests read; without them the tests
skip:

```sh
eval "$(bash e2e/forgejo.sh)"
go test -tags e2e -run E2E -count=1 -v ./internal/app
```

CI runs them in the `e2e` job of `.github/workflows/build.yml`.

## Quick start

**On the server**, create an invite and run the join endpoint:

```sh
collab-server invite --public-url https://git.example.com
collab-server serve \
  --public-url https://git.example.com \
  --org games \
  --admin-token <forge-admin-token>
```

**On a friend's machine**: send them `dist\collab.exe` and the invite
link. They double-click it, and Setup asks for their name, assistant, dev
folder and the invite link (Git is installed for them if missing). Then
Projects shows every game on the server; everything else happens in the
window:

| In the app | What it does |
|---|---|
| Projects: a game on the server | download it and open it |
| Projects: + Start a new game | create it on the server with the templates |
| Projects: Add a game | copy a Godot game from this computer to the server, with the templates |
| Projects: Archived games | list archived games, and Restore one |
| Project: gear by the game's name | rename, describe or archive the game for everyone |
| PLAY | run the game (downloads Godot 4.7.2, the pinned version, the first time) |
| + New (task list) | add an idea to the board |
| BUILD | open the assistant in the game folder, on the selected task |
| SUBMIT | push, open a pull request, merge it, mark the task done |
| "get them" (updates) | pull the team's latest changes |

`collab-server invite` (or `collab-invite` on the VM) and
`collab-server serve` are the server side.

### Commands, for the assistant

The assistant BUILD opens can't press buttons, so everything the window
does is also a command of the same program (`collab help` lists them;
BUILD puts the program's path in `COLLAB_APP`): `status`, `play`,
`update`, `history`, `submit`, `build`, `task ...`, `asset ...` (making
art and sound, the Assets tab's drafts, the studio's shared library and the
third-party packs), [`blender ...`](#blender-for-agents), `game ...` (the gear),
`games ...` (Projects), `profile`, `setup ...`, `join` and `app ...`.
Each takes `--json`. The collab skill (`templates/game/.agents/skills/collab`,
which the launcher writes to `.agents/skills/` and `.claude/skills/` in every
game) is their reference and says when the assistant may use each; keep it in
step with `agentcmd.go` when the window gains a button. `AGENTS.md` keeps only
the house rules: Codex reads at most 32 KiB of it, and a test holds it to 24. A command works on the game it runs in and
leaves the window's open game alone; settings it changes (a name, a
refreshed token) reach the open window, which reads the config again when
it changes on disk.

### Blender for agents

BUILD's assistants can use [MCP for Blender](https://github.com/ahujasid/mcp-for-blender)
through the launcher. This is optional and local to each computer. It needs
no studio server changes or assistant configuration.

The 94 [Blender skills](internal/blender/README.md) are offline references.
Try `collab blender skills export` and `collab blender skill godot-export`.
They work without installing Blender.

To work with a live scene on Windows, run `collab blender setup` once. Collab
uses winget to install missing Blender and uv packages, then installs the MCP
add-on. Use `collab blender setup --addons-dir PATH` when you need to target a
specific Blender scripts/addons folder. On other systems, complete these steps
manually.

1. Install Blender and [uv](https://docs.astral.sh/uv/), then open Blender
   once. Collab uses `mcp-for-blender` if installed on PATH, otherwise
   `uvx` downloads and caches version 2.5.2 on first use.
2. Run `collab blender install-addon` to install or update the add-on in
   Blender's newest detected user folder. If Blender's copy is elsewhere,
   pass `--addons-dir PATH` with its scripts/addons folder. Enable
   **Interface → MCP for Blender** in
   Preferences → Add-ons. Restart Blender after an update.
3. Open the scene and save your work. The add-on starts its server by
   itself; if it hasn't, the **MCP for Blender** tab in the 3D viewport
   sidebar (press N) shows **Connect to MCP server**: press it.
   Keep the bind address local. The default port is 9876. Set `BLENDER_PORT`
   for Collab if you changed it in Blender.
4. Run `collab blender status` and `collab blender call get_scene_info`.
   The [agent guide](templates/game/.agents/skills/collab/blender.md)
   covers discovery, JSON, Python, previews and exporting assets to Godot.

For a native MCP client, use the full path to the Collab executable as
the stdio command with arguments `["blender", "mcp"]`. Use one connection
at a time. This mode passes through the upstream protocol and logs to
stderr. All other Blender commands are short-lived.

Collab sets `DISABLE_TELEMETRY=true` and `BLENDER_MCP_SAFE_MODE=1` for
the upstream process. Safe mode checks submitted scripts. Blender can
still edit scenes and read or write files, and other local programs can
reach the add-on directly. Only use trusted agents. Optional online tools
may send content to providers and spend credits.

## The task board

The game repository's issue tracker on Forgejo. Each issue is a task:

```
number      id
title       title
state       open / closed (done)
assignees   assigned (each person adds or removes themselves)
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
- The assistant follows `AGENTS.md` (branch, close tasks, LFS lock, headless
  checks, commit trailers with credits, merge rules and conflict rules).

## Status

- Launcher, join server, forge client, templates, docs and the Wails
  window: done.
- The window has four screens:
  - **Join**: the first thing the app asks for. Type your invite code (a
    full invite link works too) and your name; that makes your account on
    the studio's development server.
    Without an invite the app cannot be used.
  - **Setup**: the assistant (Claude Code, Codex, OpenCode or your own
    command) and a dev folder; installs Git and Git LFS if missing;
    desktop shortcut.
  - **Projects**: every game on the studio server (click one that is not
    downloaded yet to download it). "Start a new game" creates the
    repository on the server with the templates as its first commit. "Add a
    game" brings in a Godot game someone already has (`addgame.go`): a copy
    goes into the dev folder and up to the server, and the original folder
    is left alone, history and all. What the game's own ignore rules and the
    studio's leave out stays behind, as does any big folder the person
    unticks. The game's `.gitignore` and `.gitattributes` gain the studio's
    lines rather than being replaced, and any assistant rules it had move
    into `GAME.md` under collab's `AGENTS.md`. If the upload stops partway,
    adding it again carries on. Archived games are folded away at the
    bottom, where anyone can restore one. The
    invite is to the server, not to one game: join once, see everything.
- The gear in the top right corner can reset the app data on this computer
  (account, settings, tasks and the saved git login) for testing the join
  from scratch. Game folders and the downloaded Godot are kept.
  - **Project**: PLAY runs the game in Godot (downloading it if needed),
    and says so when the game was saved with another Godot version.
    BUILD opens the assistant in the game folder on the selected task, and
    installs the assistant the first time if it is missing. In a task,
    Assign me / Remove me puts you on it or takes you off; several people
    can share one. SUBMIT uploads the branch and opens and merges the pull
    request; it leaves the board alone (the assistant marks tasks done). Task
    cards with their notes and comments sit on the left. The right side
    shows sync status, checked every minute, and either the selected task or
    the recent commit history. The gear by the game's name opens its
    settings (`gamesettings.go`): renaming changes `project.godot`, the top
    of `GAME.md` and the repository's name on the server; the description
    goes into `project.godot` and the server. The files change as one commit
    on main through the forge's API, so nobody's copy is touched; the
    repository is renamed by collab-server (`PATCH /api/games/{repo}`),
    since members cannot rename one. Folders keep their names. Everyone
    else's copy follows the new name the next time collab lists the games:
    the forge still answers to the old name and says the new one. Archiving
    takes a game off everyone's list.
- The `*_test.go` files at the root cover the backend without a GUI. The UI was clicked
  through against a mocked backend; BUILD/PLAY have not been run in the real
  window yet.
- There is one app, the window, plus the commands above for the
  assistant (the window's exe answers them without opening).
  Joining, listing, downloading, creating games and SUBMIT are tested
  against fake servers only, not yet against a real Forgejo.
- The task board, SUBMIT and update checks follow the open game: its repo
  is read from the folder's `origin` remote.
