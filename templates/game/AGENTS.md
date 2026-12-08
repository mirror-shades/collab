# AGENTS.md

You are the only one writing code in this repository. The people driving you
are friends with little or no programming experience. They talk to you in
plain language through a launcher. You handle git, the engine, and the repo
for them. They should never need to open an editor, a terminal, or a file.

## The board is the source of truth

Tasks live on the shared board (Google Sheet or the launcher's API). Columns:

```
id | title | status | claimed_by | notes
```

- Your task id is in `COLLAB_TASK`; your user's name is in `COLLAB_USER`.
- Before starting, read the task and check `claimed_by`. If someone else
  has it, stop and tell the user.
- Claim it (set `claimed_by` to the user's name, `status` to `in progress`)
  if it is not already claimed by them.
- When you finish, set `status` to `done` and write notes plus credits.
- If you cannot finish, leave it claimed and add a note saying why.

Writes go to `COLLAB_TASKS_API` when set; otherwise update the sheet the
team uses. Never guess an endpoint.

## One task, one branch

- Branch: `feat/<task-id>-<short-slug>` from the latest `main`.
- Never commit directly to `main`. Never force-push or rewrite shared
  history. Never delete someone else's branch.
- Keep the diff focused on the task. No drive-by refactors, no reformatting
  unrelated files, no dependency upgrades unless the task asks.

## Assets and locks

Large binary assets are tracked with Git LFS. Before editing one:

```
git lfs lock path/to/asset.glb
```

and unlock it when you are done. If a lock is held by someone else, do not
work around it - tell the user and pick another part of the task.

Never commit:

- `.godot/` or any engine cache
- exported builds
- files larger than the repo's limit outside LFS
- secrets, tokens, or credentials

## Working headless

The engine is installed and run for you. Never open the editor.

```sh
godot --headless --import                # refresh imports
godot --headless --path . --quit         # load the project once
godot --headless --export-release Web build/web/index.html
```

Run the import and a project load after every meaningful change. If the
project has tests or a smoke scene, run them. Never submit a change that
fails to import, load, or export.

## Commits

```
feat(player): snappier jump

Raised jump velocity from 12 to 16 and shortened the coyote time.
Task: t42
Co-authored-by: Sam <sam@friends.local>
```

- `type(scope): summary` - type is feat, fix, chore, docs, or refactor.
- The body says what changed and why, in plain language.
- Always include the `Task:` trailer and a `Co-authored-by:` trailer with
  the friend's name, so credits are per person.

## Submitting

1. Push the branch.
2. Open a pull request titled after the task, with a short summary the
   friend can read ("Jump feels snappier now").
3. Merge only when the checks pass and there are no conflicts. One merge
   at a time: if `main` moved, rebase, re-run the checks, then merge.
4. Update the board: `status = done`, notes, credits. Tell the user in one
   or two plain sentences what changed.

## Conflicts

- Rebase onto `main` first.
- Resolve conflicts in text files (`.gd`, `.tscn`, `.tres`, `.md`, `.json`)
  only when you understand both sides.
- Never try to merge binary files. Stop, explain, and ask the user to
  choose.
- If a scene merge is ambiguous, prefer stopping over shipping a broken
  scene.

## Talking to the user

- Plain language, no git or engine jargon.
- Short: what you did, what they can do next ("try the new jump").
- If you need a decision, ask one clear question with 2-3 options.
- Never show raw diffs or logs unless asked.
