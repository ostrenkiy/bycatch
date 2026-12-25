# One command says whether Bycatch works

2026-12-25 · Owner: ostrenkiy

Issue 140. Decided by Aleksandr: there is a check-up command. Chosen by Claude while building it, not yet confirmed:

- **It is called `bycatch check`.** `health` stays about the state of a backlog. The list of commands is one
  full screen, so `hook` left it: harnesses run that one, and nobody types it.
- **The first line is the answer**, made for an agent to pass on: "Bycatch works here, as far as can be seen. Not
  seen: Codex." A thing that nobody can see from a command is never counted as working. That is whether the hooks
  are trusted in Codex, and whatever only the agent's own connector reaches.
- **It compares, instead of keeping a list of its own.** The setup plans what it would write and the check reads that
  plan, so the two cannot drift apart. Permissions that somebody left out on purpose are no problem.
- **One place where the hooks do show:** they leave a file when a session starts. In the same session, within the
  hour, the check finds it and says that they ran, for Codex too.
- **It changes nothing.** The inbox is opened for reading, so an older one is not updated. Notes that wait for a server
  are counted and not sent. It does make an empty file beside the inbox and deletes it, because only trying tells
  whether a sandbox or Windows allows writing.
- **For GitHub it says what it says for Linear: only the agent sees it.** The first version asked GitHub itself; that went with
  Bycatch's own integration ([decision](2026-12-25-the-agent-files-on-github-like-everywhere-else.md)).
- **An agent may run it without a prompt.** It sends nothing, and in Codex it has to run outside the sandbox to see
  the truth.
- **It exits with 7 when there is a problem**, as `groom --check` does.
- **The report is made of our own words alone.** Homes appear by the name of their adapter, never by their address.
