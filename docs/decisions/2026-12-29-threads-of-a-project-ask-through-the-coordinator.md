# Threads of a project ask through the coordinator

2026-12-29 · Owner: ostrenkiy

In a project of Claude Code a coordinator talks to the person and hands work to threads. Bycatch had each thread put its notes to the person in the thread itself, which they may never open.

Decided by the owner: in projects, threads leave such questions to the coordinator. Every other use stays as it is.

Chosen by Claude, and easy to change:

- **One line in the report.** A thread that got its work from the coordinator prepares the note and ends its report with what is to be decided and what it advises, at most three lines. The coordinator reads the report anyway and puts it to the person. No extra message is sent and nobody is woken.
- **The sign is `CLAUDE_CODE_PROJECTS_SESSION=1`.** Only this value counts. Claude Code does not document it, so it may go away.
- **Without the sign, a session is an ordinary chat.** It prints the same text as before, byte for byte, which a test holds. A question asked in the thread is better than one that nobody asks.
- **With the sign, the agent looks who gave the work.** The sign is the same when the person writes in the thread themselves. Then the thread asks and answers them there, as in any chat. No program can tell the two apart, so this rests on words and an agent can get it wrong. The note waits in the inbox either way.
- **The connector's own instructions stay as they are,** because they reach every chat. Only the start text of the cloud plugin, which can see the sign, adds a part for threads and one for the coordinator.
- **A reply that the hook can't see is not judged.** In a thread the reply goes out through a tool, and the hook at the end of a turn may get neither the message nor the record of the session. It then claimed that a closed note was not mentioned, and an agent that obeys sends the same message twice. Now it stays silent there.
