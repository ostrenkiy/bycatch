# The Codex plugin

The plugin is in `codex/bycatch/`, and `.agents/plugins/marketplace.json` lists it. Both are generated: change the
templates in `internal/setup/templates/`, then run `make plugin`. How a person installs it is in
[getting started](getting-started.md#the-plugin-for-codex). Why the program is not inside is in
[the decision](decisions/2026-12-25-the-codex-plugin-fetches-the-program.md).

| File | What it does |
| --- | --- |
| `.codex-plugin/plugin.json` | Name, version (a hash of the texts) and description. |
| `hooks/hooks.json` | Four hooks: start of a session, a changed file (`PostToolUse` of `apply_patch`), end of a turn, end of a session. |
| `hooks/run.sh`, `hooks/run.ps1` | Look for the program on the PATH and where the installers put it, then hand over. |
| `hooks/no-program.txt` | What the start of a session says, once a day, where there is no program. |
| `skills/bycatch/` | The same text as everywhere else. |
| `skills/setup/` | Fetches the program with the install line after the person's yes, and sets the computer up. |

All the logic is in `bycatch`. The three ways to get the hooks into Codex, the plugin, `bycatch setup` and `bycatch
init`, call the same commands. `bycatch setup` leaves hooks and skill to the plugin where Codex has it, and a hook that is
there twice acts once.

## What Codex allows

Seen with Codex 0.180.0 on Linux on 2026-12-25, with a stand-in for the model, unless something else is said.

- **Where a plugin comes from.** `codex plugin marketplace add OWNER/REPO` takes a Git repository or a folder. Codex reads
  `.agents/plugins/marketplace.json` before `.claude-plugin/marketplace.json`. It does not know the archive that our entry
  for Claude Code names, so that file alone gives it no plugin.
- **Trust.** Hooks of a plugin do not run until a person trusted them, and the trust covers the content of every file in the
  plugin. After a change they show as failed and do not run until they are trusted again. In a terminal Codex asks by
  itself at the start: "Hooks need review", with "Trust all and continue" as one of the answers.
- **Updates.** `codex plugin marketplace upgrade` fetches the repository and updates the installed plugin.
- **Hooks** of a plugin run in the terminal as well as in the app. `command` goes through a shell and `commandWindows`
  through PowerShell. Both find `PLUGIN_ROOT`, the folder of the plugin, and `PLUGIN_DATA`, a folder that outlives updates.
  On Windows the hook after a changed file takes about 0.45 s, most of it the start of PowerShell (tried by hand, without Codex).
- **The PATH.** A `bin/` folder in a plugin is not on the PATH of the agent's commands.
- **Rules and `AGENTS.md`.** A plugin can bring neither. The setup writes both: without the rule, the sandbox keeps
  `bycatch` from reaching the inbox.
- **A place to draw in.** OpenAI names skills, apps and MCP servers, and no panel. What the panel of the Claude Code plugin
  shows comes in the chat instead. Whether the Codex app shows pages that an MCP server brings was not tried (issue 164).
- **The public directory.** By OpenAI's pages, read on 2026-12-22, a plugin with hooks cannot be listed there.

## Not seen yet

The plugin has not run in a Codex that is signed in, with a real model, nor in the Codex app or on a Mac. Issue 173 stays open for it,
and the plugin goes to the repository of the downloads after that. The texts themselves were tried with Codex on Windows.
