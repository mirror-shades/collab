# Art and sound

Part of the collab skill (see [SKILL.md](SKILL.md)). The examples are bash;
in PowerShell end each with `| Out-String`, or the output is lost.

## When to make any

- Only when the person asks for art or sound or agrees to it. Each one
  costs the studio money, and each shows up with its cost on the person's
  **Profile** in the launcher. Ask before making more than a handful in
  one go, and before redoing something they already liked.
- `"$COLLAB_APP" asset status` says whether art and sound are on, at no
  cost. Run it before promising the person any in a session.
- Make one first, show it, then make the rest in the same style. Don't
  make several versions for them to choose from: comparing options is what
  the **Assets** tab is for (below).
- Match the game: use the sizes, view, outline and detail from **Art
  style** in `GAME.md`, and put them in every description. If that section
  is missing or empty, settle it with the person first as a design
  question ("chunky 16-pixel sprites, or more detailed 32-pixel ones? Seen
  from the side or from above?") and write it in `GAME.md`. Sound gets a
  **Sound** line in `GAME.md` the same way, once settled.
- Show it in the game (hook it up, then ask them to press PLAY), not as
  file names. If they want changes, generate again with a changed
  description, or `edit` it; don't hand-edit the pixels.
- Before making something, check what is already to hand: third-party
  packs (`asset packs "knight"`; free, curated by the studio) and the
  studio library (`asset library list --search "knight"`; shared by other
  games). Adding either costs nothing.

## Running the commands

Everything is saved under `assets/generated/<kind>/<name>/`, with an
`asset.json` that records how it was made, so "the same, but red" starts
from it.

- `<name>` is lowercase letters, digits, `-` or `_`, at most 60 characters,
  like `knight` or `grass_water`. An existing name is refused before
  anything is spent; add `--replace` only to remake that asset on purpose.
  Remaking art that's already been submitted is editing a binary asset:
  lock its files first (see "Assets" in `AGENTS.md`).
- `--seed N` (on `image`, `character`, `animate`, `tileset`, `edit` and
  `music`) makes a result repeatable.
- It waits until the result is ready, printing "still working..." meanwhile:
  seconds for an image or a sound, often a few minutes for characters,
  animations and tilesets. Tell the person it's on its way. It gives up
  after 15 minutes; then tell them and don't start it again on your own.
  Run it in the foreground with a long enough timeout, not in the
  background.
- Exit code 2 means art or sound is off, or the studio is out of credits.
  Say so in one sentence, use a placeholder (or carry on without the
  sound), and don't retry.
- Exit code 1 is any other failure, and the message says why. If it says
  the service is busy, wait a minute and try once more. If it points at the
  command (a bad size, a missing file), fix the command. Otherwise tell the
  person and carry on with a placeholder. Never retry in a loop: a request
  that got through may already have cost money.
- Commit generated files with the work that uses them. Don't add them to
  `CREDITS.md`: `asset.json` is their record.

## Pixel art

Drawn by Pixel Lab.

```sh
"$COLLAB_APP" asset image     <name> "description" --size 32x32 [--view side] [--no-bg] [--best]
"$COLLAB_APP" asset character <name> "description" --size 64 [--view low-top-down] [--ref file.png [--directions 4]]
"$COLLAB_APP" asset animate   <name> "action" --from assets/generated/characters/<name>/south.png [--frames 8]
"$COLLAB_APP" asset tileset   <name> "lower terrain" "upper terrain" --tile 16 [--transition "..."] [--view high-top-down]
"$COLLAB_APP" asset edit      <new name> "what to change" --from <file.png or folder>
"$COLLAB_APP" asset unzoom    <in.png> <out.png>
```

- Limits: `character --size` 32 to 256; `animate --frames` an even number
  from 4 to 16; `tileset --tile` 16, 24, 32 or 64. `--view` is `side`,
  `low-top-down` or `high-top-down`.
- What you get: `image` one picture (`--best` is slower and better);
  `character` one picture per direction (`south.png`, `north-east.png`, ...;
  8 directions, or 4 with `--directions 4` when you give `--ref`);
  `animate` numbered frames (`frame-00.png`, ...) from one starting frame;
  `tileset` connecting top-down tiles between two terrains, with the
  corner layout in `asset.json`.
- `edit` changes existing art from a sentence ("make the cape blue")
  instead of drawing it again. Give it a character's or animation's
  folder to change every picture alike; the copy keeps the same file
  names and the original is untouched. Prefer it when the person likes
  something but wants it a bit different.
- `--ref`, `--from` and `unzoom` take existing art. Art bigger than 256
  pixels a side is usually upscaled pixel art, and the launcher shrinks it
  to true size first.
- Describe the subject, its pose and its colours plainly. Say "transparent
  background" with `--no-bg` for sprites.

In the game:

- Pixel art must stay sharp: set
  `rendering/textures/canvas_textures/default_texture_filter=0` (Nearest)
  in `project.godot` once, if it isn't already.
- Build animations with `SpriteFrames` in an `AnimatedSprite2D`, and tile
  sets with `TileSet` resources, from the generated files where they are.
  Don't move or rename them: `asset.json` and teammates' scenes point at
  them.

## Sound, music and voices

Made with fal.ai, saved under `assets/generated/sounds/`, `music/` and
`voices/`.

```sh
"$COLLAB_APP" asset sound <name> "a short bright coin pickup chime" [--seconds 2]
"$COLLAB_APP" asset music <name> "calm chiptune for a forest level, loops" [--seconds 60] [--vocals] [--seed N]
"$COLLAB_APP" asset voice <name> "Halt! Who goes there?" [--voice am_onyx] [--speed 1]
```

- Each makes one file named after it (`sounds/coin/coin.wav`). Play it
  with an `AudioStreamPlayer` (or `AudioStreamPlayer2D` for sounds that
  come from a place); for music, turn on looping in the file's import
  settings.
- `sound` is 0.5 to 30 seconds; keep effects short (under 2 seconds for
  jumps, hits and pickups). `music` is 5 to 180 seconds and instrumental
  unless `--vocals`, which sings made-up lyrics. `voice` reads up to 2000
  characters at `--speed` 0.5 to 2; voices starting `af_` are women, `am_`
  men (`af_heart`, `af_bella`, `am_adam`, `am_onyx`, `am_puck`, ...).
- Describe sound plainly: what makes it, how it feels, how long ("a heavy
  wooden door creaking open slowly"). For music give genre, mood,
  instruments and tempo, and say it should loop.
- Only use voices for lines the person wrote or approved, never a real
  person's name or likeness.

## The Assets tab: the person's drafts

The person can also make art and sound themselves, in the launcher's
**Assets** tab, with the same kinds and options as the commands above.
There they can make a few versions, compare them, edit one, make another
like it, and **Add to the game** the ones they like.

```sh
"$COLLAB_APP" asset drafts                          # ids, kinds, names, states
"$COLLAB_APP" asset add <draft> <folder> [name] [--replace]
"$COLLAB_APP" asset stop <draft>
"$COLLAB_APP" asset discard <draft>
```

- Suggest the Assets tab when the person wants to explore or pick between
  looks themselves. Make art yourself when they've described what they
  want, or when it's part of the feature you're building.
- What they add goes into a folder they choose: one picture as
  `<folder>/<name>.png`, anything with several files as `<folder>/<name>/`
  with its `asset.json`. It may not be under `assets/generated/`. If they
  say they've added something, find it with `git status`, or ask where they
  put it. Then wire it in where it is, without moving or renaming it, and
  commit it with your work.
- If they ask you to add one of their drafts ("use the knight I made"),
  find it with `asset drafts` (each has an id like
  `20261201-101500-a1b2c3`, its kind, name, description and state), then
  `asset add` it to a folder that suits the project layout
  (`assets/art/characters`, say). It prints where it went and refuses to
  overwrite unless `--replace`. If several drafts fit, ask which one.
- `asset stop` stops a draft that is still being made, and `asset discard`
  throws one away (what was added to the game stays). Only when the person
  asks: they are their drafts.
- The tab keeps its drafts in `.collab/art/`. That is the launcher's
  working space: never read, edit or commit it directly; go through the
  commands above.

## The studio library

Every game in the studio can share the art and sound it makes, and pick
what another game shared. The Assets tab doesn't show it: it is reached
only through these commands, so offer it when it would help.

```sh
"$COLLAB_APP" asset library list [--kind image] [--search "knight"]
"$COLLAB_APP" asset library show <id>
"$COLLAB_APP" asset library add <id> <folder> [name] [--replace]
"$COLLAB_APP" asset library publish <draft> [--name N]
"$COLLAB_APP" asset library remove <id>
```

- `list` and `show` only read. Use them to answer "do we already have a
  knight sprite?" or to find something before making it again. Entries
  have an id like `20261211-120000-a1b2c3`, a kind, a name, who shared it
  and where it came from.
- `add` puts a shared asset in this game exactly like `asset add` does
  with a draft.
- `publish <draft>` shares one of this game's ready drafts; `remove` takes
  a shared asset out, and only the member who shared it can.
- Adding, sharing and removing change what other people see: do them when
  the person asks, not on your own. Wire an added asset into the game, then
  commit it with your work like any other file.

## Third-party asset packs

The studio server keeps a catalog of free packs (Kenney and the like) for
tiles, sprites, UI, sound effects and music. The person browses them in the
Assets tab under **Download assets**. They are the first place to look
before making new art or asking the person to find some.

```sh
"$COLLAB_APP" asset packs                      # every pack
"$COLLAB_APP" asset packs dungeon              # search names, tags, descriptions
"$COLLAB_APP" asset packs --tag tiles
"$COLLAB_APP" asset packs show <id>
"$COLLAB_APP" asset packs add <id> [--into folder] [--name n] [--force]
```

- `add` copies the whole pack into `<folder>/<name>/`, defaulting to the
  kind's folder (`assets/art/tiles`, `assets/art/characters`,
  `assets/art/ui`, `assets/audio/sfx`, `assets/audio/music`) and the pack
  id. It writes `library.json` and adds the credit line to `CREDITS.md`.
  Keep both; don't credit the pack again by hand.
- A pack can hold many files. Use what the game needs; don't edit the
  pack's files in place, and don't move them around after they are added.
  Wire them into the game where they are and commit them like any asset.
- `list`, `--tag` and `show` only read. Use `--json` for exact fields.
- Exit code 2 means the studio server has no pack catalog. Say so once and
  carry on with a placeholder or another plan.
- Add packs only when the person asks or agrees, like any other asset. A
  pack whose license is CC-BY still needs its credit; the launcher writes
  it, so leave that line alone.
