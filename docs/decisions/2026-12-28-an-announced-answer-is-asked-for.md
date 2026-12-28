# An announced answer is asked for

2026-12-28 · Owner: ostrenkiy

Now and then a turn in Claude Code ends on "I'm writing up the result now", and the person has nothing (issue 419). It looked as if the work for notes and old tasks at the end of a chat caused it. The records of chats say otherwise: it happens without Bycatch too, and only where the agent wrote nothing to the person while it worked. Its first line is then a report on where it stands, and sometimes the turn ends there.

To tell the agent beforehand did not help: one chat ended so right after it had read that a line which says that the answer is coming reaches nobody.

Chosen by Claude, not yet confirmed:

- **The hook at the end of a turn asks for the answer,** where the last message says that it is coming and nothing follows. The agent goes on and writes it.
- **It has to be sure.** After a proper answer the person would read the same twice. So a short message alone is no sign, and a message that goes on after such a line is left alone.
- **Once in a turn.** If the agent ends in the same way again, it stays.
- **Nothing is kept of the message,** only that the session was asked, as for the other questions of the hook.
- **Claude Code only, and English only.** In Codex it has not been seen, and in other languages the hook stays quiet.

Turned down:

- **To have the agent write a line at the start,** since those that did never ended so. It would put one more message into every chat to repair a rare one.
- **To say it in the answer of each command.** The last command before such an ending is often none of Bycatch's.

What it doesn't catch: a turn that ends without an answer and doesn't say that one is coming.
