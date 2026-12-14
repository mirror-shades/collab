---
name: collab
description: The collab launcher's commands ($COLLAB_APP) for this game. The task board (read, comment, add and close tasks), SUBMIT, PLAY, the team's updates, history, game and setup settings, Blender MCP for 3D models, and making art, sound and music or using the studio asset library and third-party asset packs. Use before running any $COLLAB_APP command, reading or posting on the task board, submitting work, working in Blender, or making or adding art or sound.
---

# The collab launcher's commands

The launcher keeps this skill current, like `AGENTS.md`: don't edit it.
`AGENTS.md` still applies in full; this is the reference for the launcher.

Every button and screen of the launcher has a command, so you can do
anything the person can do in the window. Run them from the game folder;
they work on the game you're in, whatever the window has open, and act as
the person (their account, their name on the board).

```sh
# bash
"$COLLAB_APP" help                         # the full list
"$COLLAB_APP" status                       # where things stand
```

```powershell
# PowerShell: always end with | Out-String, or the output is lost
& $env:COLLAB_APP status | Out-String
"Longer text" | & $env:COLLAB_APP task comment - | Out-String
```

Every example below is bash; in PowerShell write it the same way as above.

| In the window | Command |
|---|---|
| the game's header: sync, unsaved work, SUBMIT ready | `status` |
| PLAY | `play` |
| "get them" (the team's updates) | `update` |
| the history list | `history [N]` |
| SUBMIT | `submit ["title"] [-]` (description from stdin) |
| BUILD | `build [task]` (opens another assistant window) |
| the task list and a task's card | `task list [--all]`, `task show [id]` |
| + New | `task add "title" - --bug` or `--feature` (details from stdin) |
| a task's discussion | `task comment [id] "text"` |
| Assign me / Remove me | `task assign [id]`, `task unassign [id]` |
| the Assets tab | `asset ...` (see [assets.md](assets.md)) |
| local Blender and 3D models | `blender status`, `blender tools`, `blender call`, `blender exec -` (see [blender.md](blender.md)) |
| the gear by the game's name | `game show`, `game rename "Name"`, `game describe "text"`, `game archive` |
| Projects: the games list, archived games | `games list` |
| Projects: a game not downloaded yet | `games download <game>` |
| Projects: + Start a new game | `games new "Name" 2d\|3d ["description"]` |
| Projects: Add a game | `games inspect <folder>`, then `games add <folder> [--name "Name"] [--description "text"] [--leave folder]...` |
| Projects: Restore | `games restore <game>` |
| Profile | `profile` |
| Setup | `setup show`, `setup check`, `setup name "Name"`, `setup assistant <id>`, `setup terminal <cmd>`, `setup folder <dir>`, `setup install git\|lfs`, `setup shortcut` |
| the invite screen | `join <invite> ["name"]`, `join --check <invite>` |
| the gear's reset | `setup reset --yes` |
| the update banner | `app version`, `app update` |

- `<game>` is a game's name, its name on the server (`games list` shows
  both) or its link. `[id]` is a task number; without one, task commands
  use your own task (`COLLAB_TASK`).
- `--json` on any command that shows something prints it as JSON, for
  when you need exact fields.
- Exit code 0 is done and 1 is failed, with the reason on stderr; tell
  the person in plain words. `submit` exits 3 when the work was sent but
  is waiting for review (see "What the buttons do with git"). `asset` has
  its own codes (see [assets.md](assets.md)).
- Folder pickers in the window are a path argument here. `games add`
  prints what it is doing as it goes; it can take minutes.

## When to use them

Reading is always fine: `status`, `history`, `task list`, `task show`,
`game show`, `games list`, `asset status`, `asset drafts`,
`asset library list`, `asset library show`, `asset packs`,
`asset packs show`, `profile`, `setup show`, `app version`. Use them
freely to answer questions ("is my work sent?", "what's on the board?",
"how much art have I made?").

Anything that changes something for the team or the person's computer is
the person's decision: run it only when they ask for it, or after they
say yes to a clear suggestion. Say what you did in a sentence.

- **Your own work:** `play` (start the game for them to try), `update`,
  `task add` for follow-ups, and `task done` on your own task, as
  described below.
- **When asked:** `submit`, `task assign`/`unassign`, `task add --bug`/
  `--feature`, comments on or `task done` for other tasks, every `asset`
  command that makes, adds, stops, discards, publishes or removes
  something, `game rename`/`describe`, `games download`/`new`/`add`/
  `restore`, `build`, `setup name`/`assistant`/`folder`/`install`/
  `shortcut`, `join`, `app update`.
- **Ask first, even when asked, and say what it means:** `game archive`
  (takes the game off everyone's list until someone restores it) and
  `setup reset --yes` (forgets the account on this computer; nothing
  works, you included, until they join again with a new invite).
- Renaming, describing and archiving change the game for the whole team
  at once, on the server; there is no SUBMIT step. `game rename` also
  changes `project.godot` and `GAME.md` on `main`: run `update` (or
  `git merge origin/main` on your branch) afterwards.
- `app update` replaces the launcher; tell the person to close collab and
  open it again.

## The task board

The team plans work on a shared task board in the launcher. Each task has a
title, notes, and a discussion where teammates (and you) comment. The
person picks a task and presses **BUILD**, which opens you on it. People
assign themselves to tasks (several can share one) and add new ideas with
**+ New**. You can read the whole board; your own task is the one you were
opened on (`COLLAB_TASK`), and the rest belong to the team.

```sh
"$COLLAB_APP" task show                    # your task with its latest discussion
"$COLLAB_APP" task show 12                 # any other task
"$COLLAB_APP" task comment - <<'EOF'        # longer messages from stdin
Line one
Line two
EOF
"$COLLAB_APP" task add "Short title" - <<'EOF'   # a new task, details from stdin
Background, what's known, what needs deciding.
EOF
"$COLLAB_APP" task done                    # mark your task finished
```

- `show`, `comment`, `assign`, `unassign` and `done` take a task number;
  without one they use your own task, and with no task of your own they
  refuse; that's expected. `add` works either way and notes which task
  raised it.
- `add` on its own is your follow-up, credited to the person's assistant.
  `add --bug` or `--feature` is the window's **+ New**: the title gets
  "Bug:" or "Feature:", the details (required) become its notes, and it is
  the person's. Use it only for their idea, in their words, when they ask.
- `.collab/task.md` is a snapshot from when you were opened. Run
  `task show` to see newer comments: at the start of a long session, before
  you finish, and whenever the person says a teammate replied.
- Comments are posted from the person's account, marked as coming from the
  assistant. Write them for the team, in plain language, a few sentences at
  most. Never post logs, code, or anything the person asked you to keep to
  themselves, and ask before posting anything that speaks for them (an
  opinion, a promise, an answer to a teammate's question).

### When to comment

Most sessions need no comment at all. The board is for the team, and every
comment interrupts someone, so stay quiet unless a teammate would act
differently for having read it. Marking the task done already shows the
team it's finished, so don't announce that you're done, summarize the
work, or say how to try it there; tell the person you're with instead.

Comment only for these:

- **Stopping unfinished:** the session ends with the task not done. Say
  what works, what's left and why, so whoever picks it up can carry on.
- **A question for the team:** a decision that belongs to someone other
  than the person you're with (another teammate's feature, art, or design
  call). Tell the person first, then post it.
- **Something others must know:** a new or changed control or input
  action, a locked asset you're waiting on, a change that affects a
  teammate's work, or a bug you found but didn't fix.

Reply to the discussion only when a comment asks this task's assistant or
person something directly and the answer helps; usually the person you're
with answers their teammates themselves. Never post thanks,
acknowledgements ("Got it"), status updates, or a restatement of what
someone already said. One comment that says it all beats several small ones.

### When to add a task

Add tasks only for things that need doing but don't belong in this one:
a technical question you can't settle now (see "Technical decisions are
yours" in `AGENTS.md`), a bug you found outside the task, or cleanup you
deliberately left for later.

Write the title as the outcome ("Bullets don't slow the game down on
laptops"). In the details, put what you know, what's undecided and why it
matters for the game. Add at most a few per session, and tell the person
each time. Design ideas are theirs to add: suggest they use **+ New**, or
offer to add it for them with `task add --feature` in their words.

### Closing your task

You close your task; nothing else does. **SUBMIT** has nothing to do with
tasks: it sends whatever is committed on the branch, which may be several
tasks' work or only part of one.

Run `task done` when the task is finished: what it asked for is built,
committed, the Godot checks are clean, and the person agrees it does what
the task asked. Ask them if it isn't clear ("Shall I mark the paddle bug
done?"). Don't close a task that is only partly done, even if the person
submits it; leave it open, and comment what's left if the session ends
there. If the board says it's already done, leave it.

Everything else on the board you do only when the person asks, for the
task they name: "put me on the pause menu task", "add a bug: the ball goes
through the paddle". Assigning only ever puts the person themselves on or
off a task.

## What the buttons do with git

You do the git work in between; the person presses buttons, or asks you
to run the same command. Know what each one does so you can explain it
and help when one fails.

- **SUBMIT** (`submit`) refuses on `main` or with anything uncommitted.
  Otherwise it pushes your branch, opens a pull request into `main` (or
  reuses the one already open for the branch), merges it, and switches the
  folder back to an up-to-date `main`. The work is then in everyone's
  game. `submit` takes a title (else it suggests one from your commits)
  and a description from stdin with `-`. Check `status` first: it says
  whether SUBMIT is ready, and why not.
- **If it can't merge**, SUBMIT says the change was sent but is "waiting for
  review" (`submit` exits 3). Usually `main` changed and the merge
  conflicts. When the person tells you, merge `origin/main` into the branch
  as `AGENTS.md` describes under "Conflicts and staying current", run the
  checks, commit, and submit again (they press SUBMIT, or you run `submit`
  if they ask). That updates and merges the same pull request. If it failed
  to upload (server unreachable), submit again later. Never push or merge
  with git to get around it.
- **Update** (`update`) appears when teammates have submitted work;
  `status` says how many are waiting. It pulls `main` into the folder, and
  only when there are no uncommitted changes. While you work on a branch
  you don't need it: `git fetch origin` and `git merge origin/main` do the
  same for your branch. On a branch, `status` also counts the changes on
  `main` the branch lacks (its `Main:` line, `mainBehind` in JSON), and
  the person sees "N new updates on main" in the header. If they ask, or
  they want to play the latest game, explain that and merge them in if the
  task needs them.
- **PLAY** (`play`) runs whatever is in the folder right now, your
  uncommitted changes included, so they can try your work before you
  commit it.

## Blender

Read [blender.md](blender.md) before using Blender. Search the offline
references with `blender skills [query]` and read one with
`blender skill <name>`. Live tools work on the person's open scene.
Check which file is open before changing it.

## Art and sound

The launcher makes pixel art, sound effects, music and spoken lines, paid
for by the studio, and shares them between the studio's games. Read
[assets.md](assets.md), next to this file, before you make, add, share or
remake any.
