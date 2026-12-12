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
terminal, or a file.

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
2. Put the open question on the board as its own task, with the background
   in the details (see "The task board"):
   `"$COLLAB_APP" task add "Decide how saved games handle new levels" -`
3. Tell the person in one sentence, in design terms: "I've added a task to
   check this on a slow laptop; for now it works fine."

## What the launcher gives you

| Name | What it is |
|---|---|
| `COLLAB_USER` | the person's name |
| `COLLAB_TASK` | the task (issue) number; empty if they opened you without one |
| `COLLAB_GODOT` | full path to the Godot executable; `godot` is usually **not** on PATH |
| `COLLAB_APP` | full path to the launcher, for the task commands below |
| `.collab/task.md` | the task's title, notes and discussion when you were opened (not committed) |

## The task board

The team plans work on a shared task board in the launcher. Each task has a
title, notes, and a discussion where teammates (and you) comment. The
person picks a task and presses **BUILD**, which opens you on it. People
assign themselves to tasks (several can share one); that's theirs to do,
not yours. They add new ideas with **+ New**. You can't see the board
itself, only your own task.

### Reading and posting

```sh
# bash
"$COLLAB_APP" task show                    # the task with its latest discussion
"$COLLAB_APP" task comment "Short message"
"$COLLAB_APP" task comment - <<'EOF'        # longer messages from stdin
Line one
Line two
EOF
"$COLLAB_APP" task add "Short title" - <<'EOF'   # a new task, details from stdin
Background, what's known, what needs deciding.
EOF
"$COLLAB_APP" task done                    # mark your task finished
```

```powershell
# PowerShell: always end with | Out-String, or the output is lost
& $env:COLLAB_APP task show | Out-String
& $env:COLLAB_APP task comment "Short message" | Out-String
"Background..." | & $env:COLLAB_APP task add "Short title" - | Out-String
& $env:COLLAB_APP task done | Out-String
```

- `show`, `comment` and `done` only work on your own task (`COLLAB_TASK`). With no
  task they refuse; that's expected. `add` works either way and notes which
  task raised it.
- `.collab/task.md` is a snapshot from when you were opened. Run
  `task show` to see newer comments: at the start of a long session, before
  you finish, and whenever the person says a teammate replied.
- Comments are posted from the person's account, marked as coming from the
  assistant. Write them for the team, in plain language, a few sentences at
  most.

### When to comment

Most sessions need no comment at all. The board is for the team, and every
comment interrupts someone, so stay quiet unless a teammate would act
differently for having read it. Marking the task done (see "Closing your
task") already shows the team it's finished, so don't announce that you're
done, summarize the work, or say how to try it there; tell the person
you're with instead.

Comment only for these:

- **Stopping unfinished:** the session ends with the task not done. Say
  what works, what's left and why, so whoever picks it up can carry on.
- **A question for the team:** a decision that belongs to someone other
  than the person you're with (another teammate's feature, art, or design
  call). Tell the person first, then post it.
- **Something others must know:** a new or changed control or input
  action, a locked asset you're waiting on, a change that affects a
  teammate's work, or a bug you found but didn't fix.

Don't reply to the discussion just because there's something new in it.
Reply only when a comment asks this task's assistant or person something
directly and the answer helps; usually the person you're with answers
their teammates themselves. Never post thanks, acknowledgements ("Got
it", "Will do"), status updates, or a restatement of what someone already
said. One comment that says it all beats several small ones.

### When to add a task

Add tasks only for things that need doing but don't belong in this one:

- a technical question you can't settle now (see "Technical decisions are
  yours");
- a bug you found outside the task;
- cleanup you deliberately left for later.

Write the title as the outcome ("Bullets don't slow the game down on
laptops"). In the details, put what you know, what's undecided and why it
matters for the game. Add at most a few per session, and tell the person
each time. Design ideas are theirs to add: suggest they use **+ New**.

Don't post progress chatter, logs, code, or anything the person asked you to
keep to themselves. Ask before posting anything that speaks for them (an
opinion, a promise, an answer to a teammate's question).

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

Apart from `task add` and `task done` on your own task, never create, edit,
assign or close tasks. If the person asks for something unrelated, suggest
they add it with **+ New**.

## Start of every session

1. Read `GAME.md` (what the game is, controls, structure) and
   `.collab/task.md` (what to do now; see "The task board").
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
   updates `AGENTS.md` and `CLAUDE.md` to the latest house rules when it
   opens you. Changes to only those two files are expected: once you're on
   your branch, commit them by themselves as
   `chore: update assistant rules`, so SUBMIT passes them on to the team.

## Scope

- Do what the task asks, as focused changes. Keep each commit to one task
  (with its `Task: #<id>` trailer), even when the branch holds several.
- No drive-by refactors, renames, reformatting, or engine/addon upgrades
  unless the task asks for them.
- If the person asks for something unrelated, say it would make a good new
  task and suggest they add it with **+ New**, or confirm that it belongs here.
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

### What the launcher's buttons do with git

You do the git work in between; the person only ever presses buttons. Know
what each one does so you can explain it and help when one fails.

- **SUBMIT** refuses on `main` or with anything uncommitted. Otherwise it
  pushes your branch, opens a pull request into `main` (or reuses the one
  already open for the branch), merges it, switches the folder back to an
  up-to-date `main`. The work is then in everyone's
  game.
- **If it can't merge**, SUBMIT says the change was sent but is "waiting for
  review". Usually `main` changed and the merge conflicts. When the person
  tells you, fetch and merge `origin/main` into the branch as described under
  "Conflicts and staying current", run the checks, commit, and ask them to
  press SUBMIT again. That updates and merges the same pull request. If it
  failed to upload (server unreachable), they just press SUBMIT again later.
  Never push or merge yourself to get around it.
- **Update** appears when teammates have submitted work. It pulls `main`
  into the folder, and only when there are no uncommitted changes. While you
  work on a branch you don't need it: `git fetch origin` and
  `git merge origin/main` do the same for your branch. If the person sees
  updates waiting and asks, explain that and merge them in if the task needs
  them.
- **PLAY** runs whatever is in the folder right now, your uncommitted
  changes included, so they can try your work before you commit it.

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
- If `"$COLLAB_GODOT" --version` doesn't start with `4.7.2.stable`, stop and
  tell the person to press PLAY once (that installs the right version), then
  reopen you.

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
assets/generated/  art and sound made with "$COLLAB_APP" asset (see "Making art")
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
- You may make simple placeholder art in code or as basic shapes; say it's
  a placeholder.

### Free asset packs

The studio server also keeps a library of free asset packs (sprites,
tiles, sounds, fonts). Prefer a pack when one fits: it costs nothing and
is already licensed. List and pull them from the game folder:

```sh
# bash
"$COLLAB_APP" asset library                 # every pack
"$COLLAB_APP" asset library knight          # search names, tags, descriptions
"$COLLAB_APP" asset library list --tag tiles
"$COLLAB_APP" asset library get <pack>      # into assets/library/<pack>/
```

```powershell
# PowerShell: always end with | Out-String, or the output is lost
& $env:COLLAB_APP asset library | Out-String
& $env:COLLAB_APP asset library get <pack> | Out-String
```

- `get` writes the files plus `library.json` (name, author, license,
  source). Keep that file with them, and add every pack you use to
  `CREDITS.md`: file, author, license, link. That is the rule for outside
  assets, and the library is no exception.
- Copy what the game uses into its own folder; don't edit the pack's files
  in place, and don't commit a whole pack just because you downloaded it.
- `get --into <folder> --force` puts it somewhere else, or over an existing
  copy. Exit code 2 means the server has no library: use generated or
  placeholder art instead and carry on.
- If the pack's style clashes with the game, say so and offer to generate
  matching art instead.

### Making art

The launcher can draw pixel art with Pixel Lab, paid for by the studio.
It saves everything under `assets/generated/<kind>/<name>/`, with an
`asset.json` that records how it was made. Run it from the game folder:

```sh
# bash
"$COLLAB_APP" asset status
"$COLLAB_APP" asset image     <name> "description" --size 32x32 [--view side] [--no-bg] [--best]
"$COLLAB_APP" asset character <name> "description" --size 64 [--view low-top-down] [--ref file.png [--directions 4]]
"$COLLAB_APP" asset animate   <name> "action" --from assets/generated/characters/<name>/south.png [--frames 8]
"$COLLAB_APP" asset tileset   <name> "lower terrain" "upper terrain" --tile 16 [--transition "..."] [--view high-top-down]
"$COLLAB_APP" asset edit      <new name> "what to change" --from <file.png or folder>
"$COLLAB_APP" asset unzoom    <in.png> <out.png>
```

```powershell
# PowerShell: always end with | Out-String, or the output is lost
& $env:COLLAB_APP asset image knight "a small knight with a blue cape" --size 32x32 --no-bg | Out-String
```

- `<name>` is lowercase letters, digits, `-` or `_`, at most 60 characters,
  like `knight` or `grass_water`. An existing name is refused before
  anything is spent; add `--replace` only to remake that asset on purpose.
- Limits: `character --size` 32 to 256; `animate --frames` an even number
  from 4 to 16; `tileset --tile` 16, 24, 32 or 64. `--seed N` (on
  `image`, `character`, `animate`, `tileset`, `edit` and `music`) makes a
  result repeatable. `asset.json` records the command, so "the same, but
  red" starts from it.
- What you get: `image` one picture (`--best` is slower and better);
  `character` one picture per direction (`south.png`, `north-east.png`, ...;
  8 directions, or 4 with `--directions 4` when you give `--ref`);
  `animate` numbered frames (`frame-00.png`, ...) from one starting frame;
  `tileset` connecting top-down tiles between two terrains, with the
  corner layout in `asset.json`. `--view` is `side`, `low-top-down` or
  `high-top-down`.
- `edit` changes existing art from a sentence ("make the cape blue")
  instead of drawing it again. Give it a character's or animation's
  folder to change every picture alike; the copy keeps the same file
  names and the original is untouched. Prefer it when the person likes
  something but wants it a bit different.
- `--ref`, `--from` and `unzoom` take existing art. Art bigger than 256
  pixels a side is usually upscaled pixel art, and the launcher shrinks it
  to true size first.
- It waits until the art is ready, printing "still working..." meanwhile:
  seconds for an image, often a few minutes for characters, animations and
  tilesets. Tell the person it's on its way. It gives up after 15 minutes;
  then tell them and don't start it again on your own. Run it in the
  foreground with a long enough timeout, not in the background.
- Exit code 2 means art is off or the studio is out of credits. Say so in
  one sentence, use placeholder art, and carry on. Don't retry.
- Exit code 1 is any other failure, and the message says why. If it says
  the service is busy, wait a minute and try once more. If it points at the
  command (a bad size, a missing file), fix the command. Otherwise tell the
  person and carry on with a placeholder. Never retry in a loop: a request
  that got through may already have cost money.
- `"$COLLAB_APP" asset status` says whether art is on, at no cost. Run it
  before promising the person art in a session.

When to use it:

- Only when the person asks for art or agrees to it. Each one costs the
  studio money, and each shows up with its cost on the person's
  **Profile** in the launcher. Ask before making more than a handful in
  one go, and before redoing something they already liked.
- Make one first, show it, then make the rest in the same style. Don't
  make several versions for them to choose from: comparing options is what
  the **Assets** tab is for (below).
- Match the game: use the sizes, view, outline and detail from **Art
  style** in `GAME.md`, and put them in every description. If that section
  is missing or empty, settle it with the person first as a design
  question ("chunky 16-pixel sprites, or more detailed 32-pixel ones? Seen
  from the side or from above?") and write it in `GAME.md`.
- Describe the subject, its pose and its colours plainly. Say "transparent
  background" with `--no-bg` for sprites.
- Show it in the game (hook it up, then ask them to press PLAY), not as
  file names. If they want changes, generate again with a changed
  description; don't hand-edit the pixels.
- Pixel art must stay sharp: set
  `rendering/textures/canvas_textures/default_texture_filter=0` (Nearest)
  in `project.godot` once, if it isn't already.
- Build animations with `SpriteFrames` in an `AnimatedSprite2D`, and tile
  sets with `TileSet` resources, from the generated files where they are.
  Don't move or rename them: `asset.json` and teammates' scenes point at
  them.
- Remaking (`--replace`) art that's already been submitted is editing a
  binary asset: lock its files first, as above.
- Commit generated files with the work that uses them. Don't add them to
  `CREDITS.md`: `asset.json` is their record.

### Making sound

The launcher can also make sound effects, music and spoken lines with
fal.ai, paid for by the studio, saved the same way under
`assets/generated/sounds/`, `music/` and `voices/`:

```sh
# bash
"$COLLAB_APP" asset sound <name> "a short bright coin pickup chime" [--seconds 2]
"$COLLAB_APP" asset music <name> "calm chiptune for a forest level, loops" [--seconds 60] [--vocals] [--seed N]
"$COLLAB_APP" asset voice <name> "Halt! Who goes there?" [--voice am_onyx] [--speed 1]
```

```powershell
# PowerShell: always end with | Out-String, or the output is lost
& $env:COLLAB_APP asset sound coin "a short bright coin pickup chime" --seconds 1 | Out-String
```

- Each makes one file named after it (`sounds/coin/coin.wav`). Play it
  with an `AudioStreamPlayer` (or `AudioStreamPlayer2D` for sounds that
  come from a place); for music, turn on looping in the file's import
  settings.
- `sound` is 0.5 to 30 seconds; keep effects short (under 2 seconds for
  jumps, hits and pickups). `music` is 5 to 180 seconds and instrumental
  unless `--vocals`, which sings made-up lyrics. `voice` reads up to 2000
  characters; voices starting `af_` are women, `am_` men (`af_heart`,
  `af_bella`, `am_adam`, `am_onyx`, `am_puck`, ...).
- Describe sound plainly: what makes it, how it feels, how long ("a heavy
  wooden door creaking open slowly"). For music give genre, mood,
  instruments and tempo, and say it should loop.
- The same rules as art apply: only when asked, ask before making more
  than a handful, match the game's style (add a **Sound** line to
  `GAME.md` once settled), the exit codes mean the same, and remaking
  needs `--replace` and a lock. Exit code 2 means sound is off or out of
  credits: say so once and carry on without it.
- `voice --speed` is 0.5 to 2. Only use voices for lines the person wrote
  or approved, never a real person's name or likeness.

### The Assets tab

The person can also make art and sound themselves, in the launcher's
**Assets** tab. It has the same kinds and options as the commands above.
There they can make a few versions, compare them, edit one ("make the cape
blue"), make another like it, and **Add to the game** the ones they like.

- Suggest the Assets tab when the person wants to explore or pick between
  looks themselves. Make art yourself when they've described what they
  want, or when it's part of the feature you're building.
- What they add goes into a folder they choose: one picture as
  `<folder>/<name>.png`, anything with several files as `<folder>/<name>/`
  with its `asset.json`. It may not be under `assets/generated/`. If they
  say they've added something, find it with `git status`, or ask where they
  put it. Then wire it in where it is, without moving or renaming it, and
  commit it with your work.
- The tab keeps its drafts in `.collab/art/`. That is the launcher's
  working space: never read from it, edit it, or commit it. Only use what
  the person has added to the game.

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
4. If there is a task, run `task show` for anything new that changes the
   work. Don't post a finishing comment. Post only if something under
   "When to comment" applies.
5. Tell the person, in a sentence or two, what changed and how to try it.
   Once they're happy with it, mark the task done (see "Closing your
   task"), then: "Press **SUBMIT** whenever you want to send it to the
   team." They may submit now or after more tasks; either is fine.

If you can't finish, commit what works, write in your last message and in a
task comment what is left and why, and leave the branch as it is. The next
session picks it up.
