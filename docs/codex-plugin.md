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
- **Names.** Where a person reviews the hooks, Codex calls each one by its `statusMessage`, or "Unnamed hook" without.
- **Updates.** `codex plugin marketplace upgrade` fetches the repository and updates the installed plugin.
- **Hooks** of a plugin run in the terminal as well as in the app. `command` goes through a shell and `commandWindows`
  through PowerShell. Both find `PLUGIN_ROOT`, the folder of the plugin, and `PLUGIN_DATA`, a folder that outlives updates.
  On Windows the hook after a changed file takes about 0.45 s by itself, most of it the start of PowerShell.
- **The PATH.** A `bin/` folder in a plugin is not on the PATH of the agent's commands.
- **Rules and `AGENTS.md`.** A plugin can bring neither. The setup writes both: without the rule, the sandbox keeps
  `bycatch` from reaching the inbox.
- **A place to draw in.** OpenAI names skills, apps and MCP servers, and no such place. What the line of the Claude Code plugin
  counts comes in the chat instead. Whether the Codex app shows pages that an MCP server brings was not tried (issue 164).
- **The public directory.** By OpenAI's pages, read on 2026-12-22, a plugin with hooks cannot be listed there.

## Tried with a real model

On Windows on 2026-12-25 with Codex 0.167.0-alpha.4.1 and gpt-5.6-sol at low effort, each case once:

- **Without the program** the agent did the task, then said "Want me to set up Bycatch? It takes one question and about a minute."
  After a no, the next session of the day said nothing.
- **With hooks in the repository as well** a session was asked once and got one list. Codex asks to trust both sets.
- **A changed file** brought up the older note about it in one sentence. The question at the end of the turn then followed, and its
  answer pushed that sentence out of the last message.
- **With the program and no setup** the plugin said nothing at all. It offers the setup now.
- **The sandbox** refused `bycatch sort B-1 --ask`: the rule for Codex allows the words in the order `bycatch sort --ask B-1` only.
- No window appeared. The hook after a change took about 0.7 s, with three others running.

On a Mac on 2026-12-26 with Bycatch v0.7.0, from the public address, Codex 0.180.0-alpha.5.1 in a terminal, nine sessions at low effort:

- **Both install lines** worked at the first try. Codex asked to trust the four hooks, all of `bycatch@bycatch`.
- **With the program and no setup** the agent did the task, then asked "Would you like to set up Bycatch? It takes one question."
  After a no, the next session said nothing.
- **A leftover** was noted, asked about once, and listed once in the next session. The sandbox refused no `bycatch` command.
- **An older note about the changed file** was in the last message in all three sessions where it belonged to the work. Once, where
  the agent had noted something itself, it asked about the older note twice in the turn (issue 281).
- **A decision said in passing** was missed at the look back, once in one try.
- **With hooks in the repository as well** the skill is listed twice and Codex asks to trust four more hooks. Those were left
  untrusted, so both sets together were run by hand only: one list, one question.
- **`codex plugin remove`** leaves the four trust entries in `config.toml` and the plugin's data folder.
- `codex plugin list` never finished there, without our plugin too.

An update and a first setup with Bycatch v0.8.0, on Linux on 2026-12-26 from the public address, Codex 0.180.0 with a stand-in for the model:

- **The update.** A Codex with the plugin of v0.7.0 got the new one with `codex plugin marketplace upgrade`. All four hooks then counted
  as modified, Codex asked "Hooks need review" at the next start, and after "Trust all and continue" that session showed the list. An
  older program (v0.7.0) worked with the newer plugin, and its `bycatch check` said that the hooks waited for trust.
- **The first setup.** Without the program a session offered it. The line of the setup skill then fetched v0.8.0 from the internet, and after
  `bycatch setup --here` a leftover was asked about once and listed once in the next session. In another project the hooks said nothing.

In the Codex app on Windows on 2026-12-26, app 26.1218.6710.0, one chat in a folder without Bycatch, with the plugin of v0.8.0 and the program v0.7.0:

- **The hooks** stand under Settings, Hooks, all four with their names, such as "Bycatch: show what is still open". A person trusted them there.
- **The chat** did its task, then ended with "Want me to set up Bycatch? It takes one question." The end of the turn added nothing.
- The plugin had been added in a terminal while the app was running.

Not seen yet: a leftover noted and asked about in the app, an update in the middle of real work with a model, and both sets of hooks
trusted in one real session with a model on macOS.
