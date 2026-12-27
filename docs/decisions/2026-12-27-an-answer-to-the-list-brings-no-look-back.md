# An answer to the list brings no look back

2026-12-27 · Owner: ostrenkiy

A person saw the list of what waits, and said "yes to 1, drop 2". The agent did both and wrote what became of each. Then the question at the end of the turn came, whether
something was only mentioned, and the agent wrote the same once more in other words. It is one of the first things a new user meets, so it was repaired before the release.
This adds to [a question about the notes is answered once](2026-12-26-a-question-about-the-notes-is-answered-once.md).

Chosen by Claude while building it, not yet confirmed:

- **A turn in which the person's word on a note was passed on, and no work was done, brings no question about what was only told.** Their word is `sort` with `--yes`, `--no` or
  `--answer`. Nothing that waits for a person leaves the inbox for a yes or a no without one of these, so an agent that sorts by itself is not taken for it.
- **Work is a changed file, code that was run, and a helper that was sent off.** Running code means tests, builds and scripts. First it was the other way round: anything but a few known commands brought
  the question. Agents look round in too many ways for that, with `git status`, `ls docs/tasks` or a look at the task that `sort` has just written.
- **A program that Bycatch does not know is taken for looking.** That can be wrong, for a test runner that is on no list, or a program started from inside quotes. It costs little: the question comes at the
  end of the next turn with other work. The other mistake makes a person read the same answer twice.
- **So reading the code alone brings no question in such a turn,** even where the agent came upon something there. That question comes later too.
- **What a shell line writes counts as well:** output that goes to a file, `rm`, `sed -i`, `git checkout` and the like, and the same in PowerShell. Filing doesn't: `git add`, `commit` and `push`, `gh`, a tool of a connector.
- **What Claude Code keeps in its own memory is no work.** It may write there what the person has just decided. That memory is on by default. It lies beside the records of the sessions, or where `autoMemoryDirectory` says;
  Bycatch reads that from the settings of the person and of the project. A place that only a managed policy or `--settings` names is not found, so there the question still comes. Temporary files are no work either.
- **The question is put off and not spent,** and comes at the end of the next turn with other work.
- **A note that the agent made in that turn is asked about all the same.**
- **In Codex the older rule stays for now:** anything but a few known commands brings the question, a tool of a connector too.
