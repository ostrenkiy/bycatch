# What a Codex plugin would need

A note for a later slice. Nothing here is built. What Codex allows was read on 2026-12-22 in its
pages on [hooks](https://learn.chatgpt.com/docs/hooks),
[rules](https://learn.chatgpt.com/codex/agent-configuration/rules) and
[building plugins](https://developers.openai.com/plugins/build/plugins); no Codex session has
been run with the loop.

## What is there today

`tq init` writes files into the repository for Codex, with or without the loop: two hooks in
`.codex/hooks.json`, allow rules in `.codex/rules/tq.rules`, the skill in `.agents/skills/tq/`
and a block in `AGENTS.md`. On the loop a Codex session therefore gets the brief and the loop's
skill. It is not asked to sort at the end of a turn, and the block in `AGENTS.md` still describes
the tracker ([issue 5](https://github.com/ostrenkiy/tq/issues/5)).

All the logic is in `tq`, and it serves Codex already. Fed by hand with the fields Codex
documents, `tq hook stop --harness codex` answers `{"decision":"block","reason":…}`, which is what
Codex takes to go on, and it prints nothing the second time.

## What to add

1. **A manifest.** `plugin.json` at the root of the plugin, with a name, a version and a
   description. `.codex-plugin/plugin.json` is the older place and still read.
2. **The skill**, in `skills/tq/SKILL.md`. It is the text of the Claude Code plugin, which names
   no harness.
3. **Three hooks**, in `hooks/hooks.json`:

   | Event | Command | Timeout |
   | --- | --- | --- |
   | `SessionStart` | `tq hook session-start --harness codex` | 10 s |
   | `Stop` | `tq hook stop --harness codex` | 10 s |
   | `SessionEnd` | `tq hook session-end --harness codex` | 3 s, the most Codex gives it |

   An entry has a `command` and can have a `commandWindows` for Windows. There is no list of
   arguments as in Claude Code.
4. **A target in `make plugin`**, which generates the tree from the templates `init` uses, and
   the test that keeps the two the same.
5. **The same Stop entry in what `init` writes**, for people who do not install the plugin. Codex
   ties its trust in a hook to a hash of it, so everybody has to review the hooks again after
   the change.

## What a person has to do

- Trust the hooks. Codex skips a new or changed hook until it was reviewed with `/hooks`, and
  installing a plugin does not trust its hooks.
- Allow the commands. The page on plugins names no way for a plugin to carry rules, so the allow
  rules stay a file that `tq init` writes or a person adds. The store lies outside the
  repository, where the default sandbox does not let a command write; a rule lets it run outside
  the sandbox.
- Not have both. With the plugin and `init`'s files in one repository every hook would run twice.

## To find out first

- **Whether hooks in a plugin run outside the desktop app.** The page on plugins says they are
  supported for plugins installed by hand in Codex desktop; the page on hooks rules them out only
  for cloud orchestration. A plugin with hooks cannot be in the public directory.
- **How `tq sort --send` reaches GitHub.** `init` writes no allow rule for `sort`. Whether Codex
  then asks the person, has its automatic review decide, or lets the command fail depends on the
  approval setting, and the pages do not spell it out. Nor do they say whether a command that is
  let out of the sandbox has the network, which `gh` needs.
- **Whether a hook's command runs through a shell**, and which one on Windows. `init`'s two entries
  are shell one-liners; the ones above need none.
- **A limit on being asked again.** Claude Code stops after eight times in a row. The page on hooks
  names none for Codex. `tq` asks once and heeds `stop_hook_active`, so it should not matter.
- **The session id.** The hooks take it from their input. The commands of a session take it from
  `CODEX_SESSION_ID`, which was seen in a run on 2026-12-12 and is not in the pages read.
