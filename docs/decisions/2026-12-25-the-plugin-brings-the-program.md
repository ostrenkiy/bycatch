# The Claude Code plugin of a release brings the program

2026-12-25 · Owner: ostrenkiy

ostrenkiy chose on 2026-12-25 that everything comes in one plugin (issue 21). Chosen by Claude while building
it, not yet confirmed:

- **The release tool packs the plugin**, with the programs of all systems in one zip of 38 MB. They are not
  committed: each release would add 88 MB to the history.
- **It is listed in the repository of the downloads** (`ostrenkiy/homebrew-tap`), beside the entries for Homebrew
  and Scoop, by the address and the checksum of the zip. So one place says what the current version is.
- **Its version is the one of the release**, not a hash of the texts as in the light plugin. Claude Code keeps
  an installed plugin until the version changes, and most releases change only the program.
- **The light plugin in `plugin/` stays.** claude.ai, Cowork and Anthropic's directory refuse a plugin with a
  `bin/` folder, and the light one has none. It needs `bycatch` on the PATH.
- **The hooks always start the plugin's own program**, also where another one is installed. Looking for the
  newer of the two would cost time at every hook and make it unclear which one ran. The price: after an update of
  only one of them that changes how the inbox is stored, the older one refuses until it is updated too.
- **`/bycatch:setup` sets up a repository.** A person who has only the plugin has no `bycatch` in their terminal, so
  they could not run `bycatch init` themselves.
- **People with Codex get no such plugin yet.** They install the program and run `bycatch init`; what a plugin for
  Codex needs is in [codex-plugin.md](../codex-plugin.md).

Tried with Claude Code 2.1.358 on Linux (a stand-in for the model), Windows and an ARM Mac (real sessions), each without
another `bycatch` on the PATH: the hooks start, Claude finds the program, a note is asked about once and shows in the
next session. On Windows the hooks start `bycatch.exe` directly, with no shell between.

Before the first release that has it:

- **Commit the `marketplace.json` that the release tool writes** to `.claude-plugin/` in the repository of the downloads.
  Without it the install line finds nothing.
- **Install it by that line on a Mac.** macOS stops a program that carries the "downloaded" mark, and a hook would then wait
  until its limit. Claude Code should not set the mark, but only a real download shows it.
- **Try it on a Windows computer without Git for Windows.** The hooks need no Git Bash; whether Claude finds the
  program there is not known yet.
