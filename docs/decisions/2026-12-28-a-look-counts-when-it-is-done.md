# A look through the old tasks counts when it is done

2026-12-28 · Owner: ostrenkiy

The [one look through the old list](2026-12-28-the-old-list-is-looked-through-once.md) counted as done as soon as the list was printed. An agent asked for it in one command with several long files. The harness cut what they printed, the list was gone, and the next call said that there is nothing to check.
The person would never have heard that their one look was lost.

Chosen by Claude, and easy to change:

- **The agent says when it is through,** with `prime --looked`. Until then the same session gets the same list again, and a later session gets it as it is by then.
- **The list comes in parts of at most 9,000 characters.** Claude Code cuts what a command prints at 30,000 characters and Codex at about 40,000 bytes, for all that is joined in one command. Each part can be read again, and the look can't be closed before all were read. The brief asks for a command of its own.
- **One session at a time.** While one looks through the list, another is told so and gets none, for two hours. If the first one ends in the middle, a later session begins anew. This holds for all who share the inbox.
- **After three sessions that never said that they are through, the list comes once a week.** An agent that forgets it should not make every session pay.
- **The question at the end of a session names a look that is still open.**

The price: three to four commands more for a long list, and one that closes it. An agent can still say that it is through without having looked. Nothing in the program can tell.
