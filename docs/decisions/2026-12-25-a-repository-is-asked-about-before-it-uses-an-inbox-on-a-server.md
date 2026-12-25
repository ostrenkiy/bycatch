# A repository is asked about before it uses an inbox on a server

2026-12-25 · Owner: ostrenkiy

ostrenkiy agreed on 2026-12-25 to issue 143: with a server, a repository uses the inbox of the project it names
only after a person said yes on that computer. Chosen by Claude while building it, not yet confirmed:

- **One yes for each repository and computer.** Worktrees need none. A repository that the computer had on
  record before this version keeps its place, whether a person ran `bycatch init` there or its own first command
  put it there: those versions wrote both alike. Since the
  release after v0.5.1 the record tells the two apart, and only a person's word counts for a server
  (corrected on 2026-12-25, when the update of a computer showed that the text had promised more).
- **`bycatch setup --here` is the yes**, beside `bycatch init`. It changes nothing in the repository.
- **Notes made before the yes wait** on the computer and go in with it, because the session that made them is gone by then.
- **Cloud machines name repositories by address** (`bycatch setup --trust`), in their setup script. Trusting
  everything on such a machine was built first and taken out again: it holds only as long as nobody
  clones anything else there.
- **Only the remote `origin` counts.** Another remote can be a stranger's, such as one added to look at a
  pull request.
- **The key stays the outer limit.** A check by the program does not hold back code that has the key, so the
  guide recommends a key for the cloud that opens only the projects needed there.
