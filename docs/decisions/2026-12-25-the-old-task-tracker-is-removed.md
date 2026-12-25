# The old task tracker is removed

2026-12-25 · Owner: ostrenkiy · issue 147

Bycatch began as a task tracker for agents: `claim`, `ready`, `done`, its own database, its own rules. Since the inbox
came, it stayed in the program beside it. ostrenkiy decided on 2026-12-25 to delete it if it is not needed, does harm and makes the
product less simple; Git keeps it.

**It was not needed.** A new repository gets the inbox, and tasks go to the tool a project has
already. **It did harm.** Bycatch says that it replaces no tracker, and had one. A repository without a rules file fell back to it
without a word, so `bycatch add` filed a task there that nobody ever saw. An agent met 29 commands, 11 of them for
something it must not use. And it was about a third of the code.

## What stays of it

- **Nobody loses a task.** The file of the tracker is only read, never changed or deleted. While something is open in it, a
  session says so, and `bycatch export` writes everything out. After that it is quiet.
- **An old command says what to do now,** because skills and notes from before still name them.
- **Older programs keep working with a newer server.** Their hooks ask for the tracker in every session and get an empty
  one. What a person asks for is refused with the reason.
- **A server that updates itself still takes the new version.** Its script, which no server renews by itself, asks
  a new version for the tracker's ready tasks before it installs it. That question is answered for the script alone.
- **`claim_ttl` in a project file, and `--inbox` and `--allow-query` of `bycatch serve`,** are read over.

## Chosen while building it, not confirmed by the owner

- **A server always shares its inboxes.** `--inbox` was there because the tracker was the main thing. Now a server without it would
  have nothing to do.
- **A repository without a rules file has no inbox, and says so.** `bycatch add` there fails with the way to `bycatch init`. It does not
  make an inbox by itself, because a person decides that. A computer set up as a whole (`bycatch setup`) gives each repository one, and now also
  one that has only the project file of the old tracker: `setup` says "every Git repository", and the tracker was the reason for the
  exception.
- **The messages say "inbox" for what a project has.** They said "backlog", which is now only the list that `health` and
  a clean-up look at.
- **`bycatch health` no longer reads the tracker's file.** Its rules stay. So did the ranker for likely duplicates, until
  [the closest tasks](2026-12-25-the-agent-reads-the-closest-tasks.md) replaced it.
- **DESIGN.md keeps its section numbers.** Sections 3 to 6 are gone, and the code names the others by number.

## Getting it back

v0.6.0 is the last version with the tracker. Its code: `git show v0.6.0:internal/core/hub.go`, or all of it with
`git worktree add ../bycatch-v0.6 v0.6.0`. What it was built from: `docs/SPEC.md` and `docs/tracker.md` of that version. The program of
v0.6.0 opens the old file as it is.
