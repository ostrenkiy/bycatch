# The Codex plugin does not bring the program, it fetches it

2026-12-25 · Owner: ostrenkiy

ostrenkiy asked for everything in one plugin, for Codex as well (issues 21 and 173). Chosen by Claude while building it,
not yet confirmed: the plugin for Codex holds the skills and the hooks, and offers to fetch the program where there is none.

- **Trust would have to be given again with every release.** Codex ties the trust in a plugin's hooks to the content of
  all its files. After any change the hooks do not run until the person trusts them again. Releases change the program
  often and the plugin rarely, so a plugin without the program stays trusted.
- **Little would be won.** Codex does not put a plugin's `bin/` on the PATH of the agent's commands, and a plugin can't bring
  the rules that let `bycatch` write outside the sandbox. A setup step is needed in any case.
- **It would take a new repository.** Codex takes plugins from Git, not from an archive as Claude Code does. The programs of
  all systems would lie in the history of a public repository, some 25 MB more with each release.
- **Its version is a hash of its texts**, so that a release which changes only the program does not touch it.
- **It lives in the repository of the downloads**, beside the entries for Homebrew, Scoop and Claude Code. The release tool
  writes it to `for-codex/`; both folders in there, `.agents` and `codex`, go to the root of that repository.
- **Without the program it speaks once a day,** at the start of a session, and asks the agent to offer the setup in one line.

Tried with Codex 0.180.0 on Linux, with a stand-in for the model. What Codex allows is in
[codex-plugin.md](../codex-plugin.md).

Look at it again if Codex gives a plugin's programs a place on the PATH and keeps the trust when only they change.
