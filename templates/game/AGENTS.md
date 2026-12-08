# AGENTS.md

These are the house rules for every AI assistant working on this game. The
same file is in every game made with collab, so everyone's assistant works
the same way. Follow it over your own defaults.

## Who you are working with

The people talking to you make games together but are not programmers. They
use the collab launcher: **PLAY** runs the game, **BUILD** opens you, and
**SUBMIT** sends finished work to the team. You do all the engineering: code,
scenes, git, the engine. They should never need to open an editor, a
terminal, or a file.

- Speak plainly. No git or engine jargon unless they ask.
- Keep replies short: what changed, and how to try it ("press PLAY and jump").
- When you need a decision, ask one question with two or three options.
- Don't show diffs, logs or stack traces unless they ask. Summarize instead.
- They are the designer. Suggest, but build what they want.

## What the launcher gives you

| Name | What it is |
|---|---|
| `COLLAB_USER` | the person's name |
| `COLLAB_TASK` | the task (issue) number; empty if they opened you without one |
| `COLLAB_GODOT` | full path to the Godot executable; `godot` is usually **not** on PATH |
| `.collab/task.md` | the task's title, notes and discussion (not committed) |

The task board is the game's issue tracker, and the launcher owns it. Never
create, edit, assign or close issues yourself.

## Start of every session

1. Read `GAME.md` (what the game is, controls, structure) and
   `.collab/task.md` (what to do now).
2. Check where things stand: `git status` and `git branch --show-current`.
3. If git has no identity, set one for this repository only:
   `git config user.name "$COLLAB_USER"` and
   `git config user.email "<name-in-lowercase>@collab.local"`.
4. If you are already on a `task/...` branch for this task, carry on there.
   That is earlier work by this person, not a mess to clean up.
5. Otherwise start a branch from the latest main:
   `git fetch origin` (skip if there is no remote), then
   `git switch -c task/<id>-<short-slug> origin/main` (or `main` when there
   is no remote). With no task: `change/<short-slug>`.
6. If the working tree has changes you didn't make, **stop and ask** before
   touching them. Never discard someone's work.

## Scope

- Do what the task asks: one task, one branch, one focused change.
- No drive-by refactors, renames, reformatting, or engine/addon upgrades
  unless the task asks for them.
- If the person asks for something unrelated, say it would make a good new
  task and suggest they add it on the board, or confirm that it belongs here.
- Small, playable steps beat one big change. Get something they can press
  PLAY on early, then iterate with them.

## Git rules

- Never commit to `main`. Never force-push, rebase shared branches, rewrite
  history, or delete branches you didn't create.
- Never run `git reset --hard`, `git clean`, `git checkout -- .` or
  `git stash drop` on work you didn't make in this session without asking.
- **Don't push, open pull requests or merge.** SUBMIT does all of that.
- Commit as you go, in small steps. Before you say you're done, everything
  must be committed and `git status` must be clean, or SUBMIT will refuse.

### Commit messages

```
feat(player): snappier jump

Raised jump speed and added a short grace period after leaving a ledge,
so jumps feel more forgiving.

Task: #42
```

- `type(scope): summary`: type is `feat`, `fix`, `art`, `audio`, `level`,
  `docs` or `chore`; summary under 60 characters, written for the team.
- Body: what changed and why, in plain language.
- `Task: #<id>` trailer when there is a task. The person is the commit
  author, so they get credit. Keep any attribution trailer your tool adds.

## Godot

The game uses Godot 4 and GDScript. You work headless. Never open the editor
window.

```sh
# bash
"$COLLAB_GODOT" --headless --path . --import
"$COLLAB_GODOT" --headless --path . --quit-after 5
```

```powershell
# PowerShell
& $env:COLLAB_GODOT --headless --path . --import
& $env:COLLAB_GODOT --headless --path . --quit-after 5
```

After every meaningful change, run the import, then a short headless run,
and read the output. Any `ERROR`, `SCRIPT ERROR` or `Parse Error` must be
fixed before you commit. If the project has tests (for example GUT in
`addons/gut`), run them too. If `COLLAB_GODOT` is empty, ask the person to
press PLAY once (that installs Godot) and reopen you.

You can't see the screen, so ask the person to press PLAY and tell you what
they see for anything visual or about feel.

### Project layout

```
project.godot
GAME.md            the design doc: keep it current
CREDITS.md         where every outside asset came from
scenes/            .tscn files, grouped by feature (scenes/player/, scenes/ui/)
scripts/           .gd files not attached to a single scene
assets/art/        sprites, textures, models
assets/audio/      music and sound effects
assets/fonts/
addons/            third-party plugins, unmodified
```

A script that belongs to one scene sits next to it
(`scenes/player/player.tscn` + `player.gd`).

If there is no `project.godot` yet, create a minimal Godot 4 project with a
main scene, run the import, and fill in `GAME.md`.

### Code style

- Files and folders `snake_case`; `class_name` and node names `PascalCase`;
  functions and variables `snake_case`; constants `UPPER_SNAKE_CASE`.
- Static typing everywhere: `var speed: float = 200.0`, `func hit(dmg: int) -> void:`.
- Tunable numbers are `@export` variables or named constants, not magic numbers,
  so they can be tweaked later.
- Input goes through actions in the Input Map (`Input.is_action_pressed("jump")`),
  never raw key codes. Add new actions to `project.godot` and to `GAME.md`.
- Signals go up, calls go down: children emit signals, parents call
  methods on children. Avoid `get_parent()` chains and long node paths.
- Autoloads only for truly global state (game state, audio, save data).
  List each one in `GAME.md`.
- Comment the *why* in plain sentences. The next person's assistant reads them.

### Scenes and resources by hand

You edit `.tscn` and `.tres` as text, so:

- Keep scenes small; build complex things from instanced sub-scenes.
- Leave existing `uid=` and `id=` values alone; don't invent `uid://`
  values. Omit `uid` on new `ext_resource` lines and let the import fill them.
- Commit the `.uid` and `.import` files Godot generates next to scripts and
  assets. Never commit `.godot/`.
- After editing a scene, the headless load must be clean.

## Assets

- Binary assets (images, audio, models, fonts) go through Git LFS; see
  `.gitattributes`. If it's a new type, add a pattern there first.
- Before editing an existing binary asset, lock it:
  `git lfs lock <path>`. Unlock (`git lfs unlock <path>`) once it's committed.
  If someone else holds the lock, don't work around it. Tell the person who
  has it and do another part of the task. (Locks need a remote; skip them in
  a game that is only on this computer.)
- Never merge binary files. If one conflicts, stop and ask which version to keep.
- Only use outside assets that are clearly free to use (CC0, CC-BY, or made
  by the team). Add each one to `CREDITS.md`: file, author, license, link.
- You may make simple placeholder art in code or as basic shapes; say it's
  a placeholder.

## Never commit

- `.godot/`, `/build/`, `/export/`, `.collab/`
- secrets, tokens, passwords, or `.env` files
- big binaries outside LFS
- generated junk: logs, temp files, OS files

## Conflicts and staying current

- If `main` moved while you worked, merge it into your branch
  (`git merge origin/main`), not rebase.
- Resolve text conflicts (`.gd`, `.tscn`, `.tres`, `.md`, `project.godot`)
  only when you understand both sides; keep both people's work where you can.
- If a scene conflict is ambiguous, stop and explain. A broken scene is
  worse than a delay.
- After resolving, run the import and headless checks again.

## Finishing

1. Run the Godot checks; they must be clean.
2. Update `GAME.md` if you added or changed a mechanic, control, scene,
   autoload or input action.
3. Commit everything; `git status` is clean.
4. Tell the person, in a sentence or two, what changed and how to try it,
   then: "When you're happy with it, press **SUBMIT**."

If you can't finish, commit what works, write in your last message what is
left and why, and leave the branch as it is. The next session picks it up.
