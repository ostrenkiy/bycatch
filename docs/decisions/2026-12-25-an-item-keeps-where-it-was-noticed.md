# An item keeps where it was noticed

2026-12-25 · Owner: ostrenkiy

ostrenkiy decided on 2026-12-25 (issue 126) that an item keeps the session, the agent, the branch, the files and a few
lines around it; that the entry in its home says it in one short line; that no password or key is copied; and
that this is the one change of the inbox format for all the pieces planned then.

Chosen by Claude while building it, not yet confirmed:

- **`origin` under `[buffer]`: `lines`, `facts` or `off`.** On with the lines in the preset, off in a file without the
  key. So nothing changes in a project until somebody adds it, this repository included, whose trial ends
  about 5 January 2027.
- *(Replaced on 2026-12-26: [they stay off a server](2026-12-26-words-of-a-chat-stay-off-a-server.md).)* **The lines go to the server as well,** where the inbox is on one. They are for whoever picks the item up on another
  computer. The guide to the shared inbox says so, next to the switch.
- **Which lines count** was made stricter a day later:
  [only where their place is certain](2026-12-26-words-of-a-chat-only-where-the-place-is-certain.md).
- **The lines never go into a home.** An issue can be public. It gets the branch, the commit and the files.
- **The program finds all of it by itself.** The skill does not mention it, because it is full. The agent already names
  files in its reason, and `--path FILE:LINE` is there for the rest.
- **A text that may hold a secret is left out whole,** not blanked. Half a sentence with a hole in it helps nobody, and
  a rule that finds where a secret begins can be wrong about where it ends.
- **The lines go when the item is sorted,** like its reason. The branch and the files stay.
- **The buffer says itself who may still open it** (`readable_from`), so that a later addition need not lock out older
  programs. This step does lock them out: a version 5 program would leave the lines behind when it sorts.
- **An item has a key for life.** The number changes when an inbox moves to a server.
- **A locked note says nothing in the open.** Branch and files stand inside the lock too, and the title is a fixed one.

## What was tried

- The program of this change with a server of v0.4.0, and the program of v0.4.0 with a server of this change: noting, showing
  and sending home work both ways. Without the facts where one side is old.
- The records of Claude Code: the form was seen in real ones on Linux. For Codex the form was reported from real
  records on Windows, and only made-up ones were read with this program.
