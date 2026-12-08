# AGENTS.md

You are the only one writing code in this repository. The people driving you
are friends with little or no programming experience. They talk to you in
plain language through a launcher. You handle git, the engine, and the repo
for them. They should never need to open an editor, a terminal, or a file.

## The board is the source of truth

Tasks are the game repository's issues. Your task is already claimed for
you (the issue is assigned to the user) before you start.

- Your task id is in `COLLAB_TASK`; the user's name is in `COLLAB_USER`.
- The launcher owns the board. Do not edit or close issues yourself.
- When the work is done, run `collab submit`. It pushes the branch, opens
  the pull request, merges it, and closes the issue with your notes.
- If you cannot finish, explain why in your final message; the issue stays
  open for the next person.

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

1. Commit everything on the feature branch.
2. Run `collab submit` with a short title and a plain-language summary.
   It pushes the branch, opens the pull request, merges it, and closes the
   issue with your notes.
3. If it cannot merge (conflicts or failing checks), rebase onto `main`,
   fix the problem, and run it again. Never force-push.
4. Tell the user in one or two plain sentences what changed.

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
