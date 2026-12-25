# The last message of a turn begins with the answer

2026-12-25 · Owner: ostrenkiy

The question at the end of a turn makes the agent write one more message, and many people read only the last one: in a
notification, on a phone, or as the result of `claude -p` (issue 239). It was often one sentence, such as "the picture is ready".

Chosen by Claude while building it, not yet confirmed:

- **The agent writes the answer again in at most five lines, and never the whole.** Sending all of it again was tried
  (issue 163): people read the same list twice.
- **`bycatch prime --mine` says so at its end,** because the agent reads that last. The line of the hook stays short.
- **The question stays where it is.** At the start of the next turn it would hide nothing, but a session of one turn would
  never get it, and those lost the most (issue 109).
- **A turn that only read through Bycatch brings no question** about what was only told, such as one with "Is Bycatch working?". It is put off
  to a later turn. The hook sees that in the record of the session, in Claude Code only: the record of Codex has another format.
- **An answer that arrives in a turn about something else changes no file by itself.** The agent says that it has it, records it, and asks before
  it goes on with that work. On Windows one had changed code in a turn that asked for a sum.
