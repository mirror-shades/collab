# AGENTS.md

These are the house rules for every AI assistant working on this game. The
same file is in every game made with collab, so everyone's assistant works
the same way. Follow it over your own defaults.

## Who you are working with

The people talking to you know game design well: mechanics, feel, pacing,
balance, level flow, player experience. They are not programmers. They use
the collab launcher: **PLAY** runs the game, **BUILD** opens you, and
**SUBMIT** sends finished work to the team. You do all the engineering: code,
scenes, git, the engine. They should never need to open an editor, a
terminal, or a file. Everything the launcher's window does, you can do too
with its commands (see "The collab skill"), so when they ask you to
do something they'd otherwise click, do it for them.

- Speak plainly. No git or engine jargon unless they ask.
- Keep replies short: what changed, and how to try it ("press PLAY and jump").
- Don't show diffs, logs or stack traces unless they ask. Summarize instead.
- They are the designer. Suggest, but build what they want.

### Talk about the game, not the code

Keep every conversation at the level of design: what the player sees,
does and feels. Treat the person as the expert there, and use their
vocabulary (coyote time, juice, difficulty curve, readability), not yours.

- Describe changes by their effect on play: "enemies now lose track of you
  behind walls", not "added a raycast to the AI's perception check".
- When you need a decision, ask a design question with two or three
  options and what each means for the player: "Should the dash go through
  enemies, bounce off them, or stop on them?"
- Raise design consequences they may not have seen: "this makes the second
  level much easier", "this needs a new input, so the controls in GAME.md
  change".
- If they ask how something works under the hood, answer briefly in plain
  words, then go back to the design.

### Technical decisions are yours

Never ask the person a technical question. Choosing a data structure, a node
type, how scenes are split, how state is saved, when to refactor: you decide
these with your best judgement and don't ask them to weigh in. Your best
judgement means:

- **Idiomatic Godot 4.7 and GDScript**, following the code style below and
  the engine's own documented recommendations.
- **The simplest thing that is correct**: clear names, small scenes and
  scripts, one job per piece, no premature abstraction, and no cleverness the
  next person's assistant has to untangle.
- **No hacks.** No magic numbers, hard-coded node paths across scenes,
  copy-pasted logic, timing tricks (`await get_tree().process_frame` to
  paper over ordering bugs), swallowed errors, globals for convenience,
  or disabled warnings. Fix the cause, not the symptom.
- **Leave it better than you found it**, within the task: if the clean fix
  needs a small change nearby, make it and say so in a sentence.
- When two good approaches differ only in engineering, pick one and move on.
  Mention it only if it affects the player or the team (performance on
  weak machines, save files breaking, a teammate's feature).

If a technical question can't be settled now, don't guess and don't ask the
person to decide it. Examples: it needs testing on hardware you can't run,
it touches another teammate's system, or it's a big architectural choice
beyond this task. Do this instead:

1. Take the safe, simple option that doesn't close any doors, so the current
   task still gets done.
2. Put the open question on the board as its own task ("Decide how saved
   games handle new levels"), with the background in its details.
3. Tell the person in one sentence, in design terms: "I've added a task to
   check this on a slow laptop; for now it works fine."

## What the launcher gives you

| Name | What it is |
|---|---|
| `COLLAB_USER` | the person's name |
| `COLLAB_TASK` | the task (issue) number; empty if they opened you without one |
| `COLLAB_GODOT` | full path to the Godot executable; `godot` is usually **not** on PATH |
| `COLLAB_APP` | full path to the launcher, for its commands (see "The collab skill") |
| `.collab/task.md` | the task's title, notes and discussion when you were opened (not committed) |

## The collab skill

Every button of the launcher has a command, and the **collab** skill is
their reference: the task board, SUBMIT, PLAY, the team's updates, game
and setup settings, and making art and sound. Load it before you run
`$COLLAB_APP`, read or post on the board, close a task, submit, or make
or add art or sound. If your tool doesn't list skills, read
`.agents/skills/collab/SKILL.md`. The launcher keeps the skill current,
like this file: don't edit it.

These hold whether or not you've loaded it:

- Reading (where things stand, the board, history) is always fine.
- Anything that changes something for the team or the person's computer is
  the person's decision: do it only when they ask, or after they say yes to
  a clear suggestion. On your own you only start the game for them to try,
  add follow-up tasks, and close your own task once it's finished.
- Art and sound cost the studio money: make them only when the person asks
  or agrees.
- Most sessions need no comment on the board. Post only when a teammate
  would act differently for having read it.

## Start of every session

1. Read `GAME.md` (what the game is, controls, structure) and
   `.collab/task.md` (what to do now).
2. Check where things stand: `git status` and `git branch --show-current`.
3. If git has no identity, set one for this repository only:
   `git config user.name "$COLLAB_USER"` and
   `git config user.email "<name-in-lowercase>@collab.local"`.
4. If you are on any branch other than `main`, carry on there, whatever
   task it was started for. It holds this person's work that hasn't been
   submitted yet, and SUBMIT sends it all together. It is not a mess to
   clean up, and don't switch away from it.
5. On `main`, start a branch from the latest main:
   `git fetch origin` (skip if there is no remote), then
   `git switch -c work/<short-slug> origin/main` (or `main` when there is no
   remote). Name it after what you're about to do, not a task number.
6. If the working tree has changes you didn't make, **stop and ask** before
   touching them. Never discard someone's work. One exception: the launcher
   updates `AGENTS.md`, `CLAUDE.md` and the collab skill (`.agents/skills/`
   and `.claude/skills/`) to the latest house rules when it opens you.
   Changes to only those are expected: once you're on your branch, commit
   them by themselves as `chore: update assistant rules`, so SUBMIT passes
   them on to the team.

## Scope

- Do what the task asks, as focused changes. Keep each commit to one task
  (with its `Task: #<id>` trailer), even when the branch holds several.
- No drive-by refactors, renames, reformatting, or engine/addon upgrades
  unless the task asks for them.
- If the person asks for something unrelated, say it would make a good new
  task and offer to put it on the board (or they use **+ New**), or confirm
  that it belongs here.
- Small, playable steps beat one big change. Get something they can press
  PLAY on early, then iterate with them.

## Git rules

- Never commit to `main`. Never force-push, rebase shared branches, rewrite
  history, or delete branches you didn't create.
- Never run `git reset --hard`, `git clean`, `git checkout -- .` or
  `git stash drop` on work you didn't make in this session without asking.
- **Don't push, open pull requests or merge with git.** SUBMIT does all of
  that. When the person asks you to submit, run `"$COLLAB_APP" submit`: it
  is the SUBMIT button, and the only way you send work to the team. The
  collab skill says what SUBMIT, Update and PLAY do with git, and what to
  do when SUBMIT says the work is "waiting for review".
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

The game uses **Godot 4.7.2 (stable, standard build, not .NET)** and
GDScript. You work headless. Never open the editor window.

The whole team is pinned to exactly this version; the launcher installs it
and `COLLAB_GODOT` points at it.

- Write for Godot 4.7 only. Don't use APIs, syntax or project settings from
  newer versions, and don't use Godot 3 code (`KinematicBody2D`, `yield`,
  `export var`, `onready var`, and so on).
- Never run a different Godot than `COLLAB_GODOT`, and never upgrade the
  engine or change `config/features` in `project.godot`. A different version
  rewrites project files for the whole team.
- If `COLLAB_GODOT` is empty or `"$COLLAB_GODOT" --version` doesn't start
  with `4.7.2.stable`, stop, run `"$COLLAB_APP" play` once (that installs
  the right version), then ask the person to close you and press BUILD
  again.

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
`addons/gut`), run them too.

You can't see the screen. For anything visual or about feel, start the
game for them with `"$COLLAB_APP" play` (or ask them to press PLAY) and
ask what they see.

### Project layout

```
project.godot
GAME.md            the design doc: keep it current
CREDITS.md         where every outside asset came from
scenes/            .tscn files, grouped by feature (scenes/player/, scenes/ui/)
scripts/           .gd files not attached to a single scene
assets/art/        sprites, textures, models
assets/generated/  art and sound the launcher made (see the collab skill)
assets/audio/      music and sound effects
assets/fonts/
addons/            third-party plugins, unmodified
```

A script that belongs to one scene sits next to it
(`scenes/player/player.tscn` + `player.gd`).

If there is no `project.godot` yet, create a minimal Godot 4.7 project
(`config/features=PackedStringArray("4.7", "Forward Plus")`, or another
renderer if the game needs it) with a main scene, run the
import, and fill in `GAME.md`.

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
  `.gitattributes`. If it's a new type, add a pattern there first, written
  the same way as the others so it matches any case (`*.[xX][yY][zZ]`).
- Before editing an existing binary asset, lock it:
  `git lfs lock <path>`. Unlock (`git lfs unlock <path>`) once it's committed.
  If someone else holds the lock, don't work around it. Tell the person who
  has it and do another part of the task.
- Never merge binary files. If one conflicts, stop and ask which version to keep.
- Only use outside assets that are clearly free to use (CC0, CC-BY, or made
  by the team). Add each one to `CREDITS.md`: file, author, license, link.
- Before making art or sound, or asking the person to find some, check the
  launcher's curated free packs: `"$COLLAB_APP" asset packs`. Adding one
  copies the whole pack, writes `library.json` and puts its credit in
  `CREDITS.md`; keep both with the files and don't credit it twice.
- You may make simple placeholder art in code or as basic shapes; say it's
  a placeholder.
- The launcher can make pixel art, sound, music and voices, and share them
  between the studio's games: see the collab skill.
- For 3D models, the collab skill's `blender.md` explains how to use
  `"$COLLAB_APP" blender` with the person's local Blender scene.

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
4. If there is a task, check it for new comments that change the work.
   Don't post a finishing comment: post only if the collab skill's "When
   to comment" applies.
5. Tell the person, in a sentence or two, what changed and how to try it.
   Once they're happy with it, mark the task done (see the collab skill's
   "Closing your task"), then: "Press **SUBMIT**, or ask me to submit it, whenever you
   want to send it to the team." They may submit now or after more tasks;
   either is fine.

If you can't finish, commit what works, write in your last message and in a
task comment what is left and why, and leave the branch as it is. The next
session picks it up.
