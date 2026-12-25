# What a Codex plugin would need

A note for a later slice. Nothing here is built. What Codex allows was read on 2026-12-22 in its
pages on [hooks](https://learn.chatgpt.com/docs/hooks),
[rules](https://learn.chatgpt.com/codex/agent-configuration/rules) and
[building plugins](https://developers.openai.com/plugins/build/plugins); one Codex session has
been run with the loop.

## What is there today

`bycatch init` writes files into the repository for Codex, with or without the loop: hooks in
`.codex/hooks.json`, allow rules in `.codex/rules/bycatch.rules`, the skill in `.agents/skills/bycatch/`
and a block in `AGENTS.md`. Without the loop there are two hooks. On it there are four, as in Claude
Code: a session gets the brief and the one old note that fits a file it changes, and is asked once at the
end of a turn to sort what it noted.

All the logic is in `bycatch`, and it serves Codex already. Fed by hand with the fields Codex
documents, `bycatch hook stop --harness codex` answers `{"decision":"block","reason":…}`, which is what
Codex takes to go on, and it prints nothing the second time. The reason is one line, the same as in Claude Code; the
rest comes from `bycatch prime --mine`.

The net beside the chat, the panel of the Claude Code plugin, has no counterpart. What OpenAI says about
plugins names skills, apps and MCP servers, and no place to draw in; whether the Codex app shows pages that an MCP
server brings was not tried. What the panel shows comes in the chat there, through the brief and the skill.

## What to add

1. **A manifest.** `plugin.json` at the root of the plugin, with a name, a version and a
   description. `.codex-plugin/plugin.json` is the older place and still read.
2. **The skill**, in `skills/bycatch/SKILL.md`. It is the text of the Claude Code plugin, which names
   no harness.
3. **Four hooks**, in `hooks/hooks.json`:

   | Event | Command | Timeout |
   | --- | --- | --- |
   | `SessionStart` | `bycatch hook session-start --harness codex` | 10 s |
   | `PostToolUse`, matcher `apply_patch` | `bycatch hook file --harness codex` | 5 s |
   | `Stop` | `bycatch hook stop --harness codex` | 10 s |
   | `SessionEnd` | `bycatch hook session-end --harness codex` | 3 s, the most Codex gives it |

   An entry has a `command` and can have a `commandWindows` for Windows. There is no list of
   arguments as in Claude Code.
4. **A target in `make plugin`**, which generates the tree from the templates `init` uses, and
   the test that keeps the two the same.

## What a person has to do

- Trust the hooks. Codex skips a new or changed hook until it was reviewed with `/hooks`, and
  installing a plugin does not trust its hooks.
- Allow the commands. The page on plugins names no way for a plugin to carry rules, so the allow
  rules stay a file that `bycatch init` writes or a person adds. The store lies outside the
  repository, where the default sandbox does not let a command write; a rule lets it run outside
  the sandbox.
- Not have both. With the plugin and `init`'s files in one repository every hook would start twice, and only the first acts.

## To find out first

- **Whether hooks in a plugin run outside the desktop app.** The page on plugins says they are
  supported for plugins installed by hand in Codex desktop; the page on hooks rules them out only
  for cloud orchestration. A plugin with hooks cannot be in the public directory.
- **How `bycatch sort --send` reaches GitHub.** `init` writes no allow rule for `sort`. Whether Codex
  then asks the person, has its automatic review decide, or lets the command fail depends on the
  approval setting, and the pages do not spell it out. Nor do they say whether a command that is
  let out of the sandbox has the network, which `gh` needs.
- **Whether a hook's command runs through a shell on macOS and Linux.** On Windows it does: PowerShell,
  seen on 2026-12-24, where `commandWindows` takes the place of `command`.
- **A limit on being asked again.** Claude Code stops after eight times in a row. The page on hooks
  names none for Codex. `bycatch` asks once and heeds `stop_hook_active`, so it should not matter.
- **The session id.** The hooks take it from their input. The commands of a session take it from
  `CODEX_SESSION_ID`, which was seen in a run on 2026-12-12 and is not in the pages read.
