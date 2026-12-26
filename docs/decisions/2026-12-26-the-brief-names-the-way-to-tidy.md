# The brief names the way to tidy

2026-12-26 · Owner: ostrenkiy

An agent was asked to clean up a backlog in a repository with Bycatch. It had the skill in its list and did not open it, and neither the brief at the start of the
session nor the section in AGENTS.md says that Bycatch has a way to clean up. So it worked without the guide. A better guide helps nobody who does not get there.

Chosen by Claude, can be changed later:

- **The brief ends with one more line:** asked to clean up, run `bycatch groom` first; asked how healthy a backlog is, run `bycatch health` first. Every session of the
  repository reads the brief, also one that never opens the skill, and also where the plugin works without files in the repository.
- **The section in AGENTS.md stays as it is.** Otherwise every repository would have to commit a new text for a line that the session has already.
- **The block keeps its limit of 1750 characters.** Where it gets too long, older titles make room, as before.
