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
- **An offer once in 20 hours** to go through what waits, on each computer, and none in cloud sessions, where nothing
  remembers the last one.
- **"Change nothing" covers notes too.** Before, the question said that a note changes nothing in the project. That was true
  and still surprised the person. The agent now says in a line what it would note.
