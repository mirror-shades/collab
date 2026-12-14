# Offline Blender references

Collab embeds a reviewed snapshot of
[arjun988/blender-skills at 7b6c2b1](https://github.com/arjun988/blender-skills/tree/7b6c2b12b00c9774d4e504f785db32ce9761f250/.claude/skills).
The [MIT license](guides/LICENSE) ships with the app and is available with
`collab blender skill LICENSE`.

The `guides/` directory contains 94 skill descriptions and 175 supporting
Markdown files. It preserves the upstream paths relative to `.claude/skills/`
and removes trailing spaces. The only excluded skill is `meshy-3d`.
`collab blender skills` searches the index. `collab blender skill <name|path>`
reads one document from the executable. Neither command starts a server,
downloads files, runs examples or registers skills in game folders.

## Review of the pinned revision

The static review covered all 270 Markdown files in the linked directory,
including front matter, links, file paths and embedded Python. The scan
found no clear sign of concealed instructions, automatic hooks, unrelated
credential access or unexpected uploads. No code from the pack was run.

- The excluded [Meshy example](https://github.com/arjun988/blender-skills/blob/7b6c2b12b00c9774d4e504f785db32ce9761f250/.claude/skills/meshy-3d/SKILL.md)
  uses an environment credential for a paid generation API, sends user
  inputs and downloads a model from a URL provided by the service.
  Excluding the guide leaves the live add-on's provider settings alone.
- The remaining examples include scene edits and an example export to
  a fixed path. Treat them as reference text. Verify the active scene,
  paths and current tool schemas before performing requested work.
- Some guides assume optional provider access, downloads or paid services.
  Check live tool schemas and provider status first. Confirm with the
  person before sending references to a provider or using operations that
  consume credits. The Meshy HTTP example is excluded with its skill.
- This review covers only the pinned skills tree. Future revisions and the
  separately installed MCP server and add-on have their own review scope.

## Updating

Review the diff against this commit before changing the snapshot. Import
only approved Markdown from the linked directory and the repository's
license. Keep the files readable in git. Leave out client settings,
installers and scripts. Update the revision and review notes, then run
`go test ./...`. The app never pulls newer instructions at runtime.
