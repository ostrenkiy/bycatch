# A repository is asked about before it uses an inbox on a server

2026-12-25 · Owner: ostrenkiy

ostrenkiy agreed on 2026-12-25 to issue 143: with a server, a repository uses the inbox of the project it names
only after a person said yes on that computer. Chosen by Claude while building it, not yet confirmed:

- **One yes for each repository and computer**, also for repositories in use before. A computer cannot tell
  those from others, and guessing would undo the point. Worktrees need none.
- **`bycatch setup --here` is the yes**, beside `bycatch init`. It changes nothing in the repository.
- **Notes made before the yes wait** on the computer and go in with it, because the session that made them is gone by then.
- **Cloud machines name repositories by address** (`bycatch setup --trust`), in their setup script. Trusting
  everything on such a machine was built first and taken out again: it holds only as long as nobody
  clones anything else there.
- **Only the remote `origin` counts.** Another remote can be a stranger's, such as one added to look at a
  pull request.
- **The key stays the outer limit.** A check by the program does not hold back code that has the key, so the
  guide recommends a key for the cloud that opens only the projects needed there.
