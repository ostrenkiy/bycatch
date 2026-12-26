# Words of a chat go with a note only where their place is certain

2026-12-26 · Owner: ostrenkiy

A note got a sentence that the agent had written two days before, about something else. The session had gone into a
worktree. Claude Code keeps the records of sessions by folder, so there were two with the same session: the one in use, and an old one. The
program took the last by the name of its folder, which was the old one. In a real collection 1 of 1,648 sessions had two.

Reading the code showed a second way to the same fault: in the right record the program went back until it found
words of the person and of the agent, each by itself, past a summary and however long ago.

Chosen by Claude while repairing it, not yet confirmed:

- **A missing line is better than a wrong one.** Whoever picks a note up believes what stands with it, and cannot check it.
- **Of several records the one that is being written to counts.** Where more than one was written to in the last ten minutes,
  none does.
- **What was asked is the message the agent works on now,** also when it is a short "yes". The longer request before it
  is no longer taken: it is an old one.
- **What was said is of the same piece of work and at most ten minutes old.** Nothing is taken from before a summary.
- **A message that a program wrote or wrapped ends the search.** The agent then works on that one. So notes from a thread of a
  Claude project mostly have no words, and that is right.
- **The hook on a file still looks further back.** It only compares words to find a fitting note and keeps none of them.
