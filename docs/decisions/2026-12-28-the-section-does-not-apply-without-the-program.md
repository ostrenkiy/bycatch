# The section in AGENTS.md does not apply where the program is missing

2026-12-28 · Owner: ostrenkiy

`bycatch init` writes a section into `AGENTS.md` that is committed and so reaches people who never chose Bycatch. It ordered every agent to run `bycatch prime`. Without the program agents tried it in vain, and some told the person that it is missing (issue 413).

Chosen by Claude, not yet confirmed:

- **The section says itself that it does not apply where the command is not found,** that nothing is to be installed, and that the person hears of it only if they ask. An agent still tries the command once, since it has no other way to know.
- **It names `.bycatch.rules.toml` for where tasks and decisions are,** and no folders. A copy of the places would be wrong after the next `bycatch homes` or a change by hand, and `bycatch check` would then report the file each time. The rules file is in the clone as well, and names a tracker as well as a folder.
- **The section for a whole computer stays as it is.** The program is on that computer.
- **Old repositories keep the old text until somebody runs `bycatch init` there** and commits what changes. The person who does it sees it in Git, and colleagues get it with their next pull. `bycatch check` says that the file is from another version. Nothing changes a committed file by itself.

The price: someone whose own program got lost hears nothing of it from the agent either. `bycatch` in a terminal, or asking the agent, shows it.
