# Codex is asked whether it trusts the hooks

2026-12-25 · Owner: ostrenkiy

ostrenkiy asked for an easier setup of the hooks in Codex (issue 296). They had typed `/hooks` in the Codex app, as Bycatch told
them to, and nothing was trusted. How it is made easier was chosen by Claude while building it, not yet confirmed:

- **Bycatch never gives the trust itself.** Other installers write the hash into `~/.codex/config.toml`. Codex asks a person on purpose,
  the form of the hash is its own affair, and there is no supported way for an installer
  ([openai/codex#21615](https://github.com/openai/codex/issues/21615), open).
- **It asks Codex instead.** `codex app-server` answers `hooks/list` with the trust of each hook, in 0.1 to 0.4 s, without a session. Like at every start
  Codex reaches its own services (`ab.chatgpt.com`, `github.com`) meanwhile and writes its
  usual files into its own folder. It is gone when the answer is there.
  OpenAI documents that request for other programs. Reading `config.toml` would show an entry but not whether its hash still fits.
- **One set of hooks is enough.** They may stand in the person's settings, in the repository and in the plugin. A hook that is trusted in one
  of them runs, so the others are no problem.
- **An agent in Codex says it in the chat.** Without hooks nothing reminds anybody, but `AGENTS.md` still makes a session run
  `bycatch prime`. That adds the one step for the person, and only where Codex said that trust is missing. Codex is asked once a day at most, and
  only in a Codex session where no hook ran, so not at each `bycatch prime` and never from Claude Code.
- **Where Codex can't be found or doesn't answer, it stays at "can't tell"**, with both ways to do it.
- **`bycatch setup` is the way with the fewest steps:** one yes for the whole computer. With `bycatch init` each repository needs its own, and
  the folder has to be trusted too. The hooks of the plugin are asked about again after any change in its files.
- **The lines of our hooks stay as they are.** The trust belongs to their exact text, the timeout included, and each change costs everybody the
  step again. So they have no `statusMessage`, and Codex lists them without a name; add one when a line has to change anyway.

Seen with Codex 0.180.0 on Linux: not trusted, trusted, and changed after it was trusted. Seen with the app on Windows (26.1218) and on a
Mac (ChatGPT 26.1215): not trusted. It took 0.3 to 0.4 s, and no process was left.
