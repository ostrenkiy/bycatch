# Notes are settled in the chat, and the agent brings them up like a colleague

2026-12-25 · Owner: ostrenkiy

ostrenkiy decided on 2026-12-25, after seeing the panel beside the chat:

- **The chat comes first.** People mostly do not open a view of their own and click through it. They want to work with their notes
  in the conversation, as they do with a colleague.
- **The agent brings up a few at a time, with a recommendation,** and the person answers in their own words.
- **The panel is an extra** and never opens by itself. The line above the text field stays and leads into the chat.

Chosen by Claude while building it (issues 163, 166 and 172), not yet confirmed:

- **Three at most,** numbered 1, 2, 3 in the message. The id of a note stands at the end in brackets: nobody has to type it,
  and it still finds the note in a later session.
- **One text about how to ask** for everything that makes an agent ask, so that Claude Code and Codex read the same. It is printed
  by the commands and not kept in the skill, which is one screen long and full.
- **The end of a turn says one line.** The person sees it, so it is written for them, and the agent gets the rest from
  `bycatch prime --mine`. It is `prime` and not `sort`, because `prime` only reads and is allowed without a prompt.
- **Claude Code gets the line as `additionalContext`,** which it shows as a word from the hook. `"decision": "block"` was shown as "Stop
  hook reported a problem". Before 2.1.163 Claude Code does not know the field: such a session is not asked, and its
  notes show in the next brief.
- **What a reply says already is not asked about.** The hook looks for the id or the title in the last message.
- **A reply that puts the session's notes to the person also answers the question about what was only told**
  (2026-12-25-a-session-is-asked-once-what-it-only-told.md). The hook knows such a reply by the ◈ above the list. The price: what
  that reply told and did not note is not asked about.
- **A "yes" says what it does:** on the list, done now, or dropped. Without that, agents took a yes to a task in both ways.
- **Only a session that starts makes the offer.** One that is resumed would spend it unseen.
- **An offer once in 20 hours** to go through what waits, on each computer, and none in cloud sessions, where nothing
  remembers the last one.
- **"Change nothing" covers notes too.** Before, the question said that a note changes nothing in the project. That was true
  and still surprised the person. The agent now says in a line what it would note.

## What the trials showed

Real sessions in a small made-up shop on Windows, 6 with Claude Code and 5 with Codex, before the last three points above.

- In all 5 sessions where the person answered, such as "yes to 1 and 3, drop 2", the answer went to the right notes.
- At the end of the first turn all 11 sessions were asked again, and only 3 noted something new. The person read the same list
  twice, once with other numbers. That is why a reply with the list now settles the question.
- "Don't change anything" was respected: nothing noted, nothing changed.
- The smallest Codex model noted nothing and put nothing to the person.
