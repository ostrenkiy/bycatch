# The last message of a turn begins with the answer

2026-12-25 · Owner: ostrenkiy

The question at the end of a turn makes the agent write one more message, and many people read only the last one: in a
notification, on a phone, or as the result of `claude -p` (issue 239). It was often one sentence, such as "the picture is ready".

Chosen by Claude while building it, not yet confirmed:

- **The agent writes the answer again in at most five lines, and never the whole.** Replaced on 2026-12-28: [it writes the whole answer](2026-12-28-the-last-message-holds-the-whole-answer.md). Sending all of it again was tried
  (issue 163): people read the same list twice.
- **`bycatch prime --mine` says so at its end,** because the agent reads that last. The line of the hook stays short.
- **The question stays where it is.** At the start of the next turn it would hide nothing, but a session of one turn would
  never get it, and those lost the most (issue 109).
- **A turn that only read through Bycatch brings no question** about what was only told, such as one with "Is Bycatch working?". It is put off
  to a later turn. The hook sees that in the record of the session, in Claude Code only: the record of Codex has another format.
- **An answer that arrives in a turn about something else changes no file by itself.** The agent says that it has it, records it, and asks before
  it goes on with that work. On Windows one had changed code in a turn that asked for a sum.

## What the tries showed

On a Mac, 5 made-up jobs in English, German and Russian, one real session of Claude Code (Sonnet 5.6) for each with the text from before and one with the
new one. All 10 got the question. Read by hand, the last message held the answer in 1 of 5 before and in 5 of 5 after. That
is a direction and no rate. As many notes waited for the person as before, 12 in each.

- One began with the notes and gave the answer second, and an answer that was short already came nearly twice. The two sentences about that
  were made clearer afterwards, and that wording has not been tried.
- "Is Bycatch working?" got one to three sentences in 5 sessions, once each, and nothing was noted.
- Not tried: Codex, a last message after finished work, and sessions of many turns.

## A question about an older note is the last word (issue 279)

The hook on a file has the agent end its reply with a question about an older note. In a real Codex session the look
back came right after it, and the last message no longer held that question. So a reply that names the note the
session was shown ends the turn, unless the session noted something itself. The words for the last message also say
that a question that is still open stands in it again.

**The look back is put off by one turn, once.** The reply after that is often short ("left it, dropped B-1") and names
the note again, so neither its length nor the name keeps the look back away then. If the person never writes again, what was only told
in that reply is not asked about.

Tried on Windows, with v0.6.0 against this change:

| | Last message asks about the note | Look back in the same turn |
| --- | --- | --- |
| Claude Code, 3 sessions each | 2 of 3, now 3 of 3 (the third had it as a point of its list) | 3 of 3, now none |
| Codex, 2 sessions each | 2 of 2, now 2 of 2 | 2 of 2, now none |

In that try the look back did not come after "no, leave it" either, because the reply was short and named the note. That was
repaired afterwards and is shown by a test, not yet by a real session.
