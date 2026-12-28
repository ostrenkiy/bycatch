# The question of the look back comes before the answer

2026-12-28 · Owner: ostrenkiy

The owner decided that every session is asked once what it told the person and did not note
([decision of 2026-12-25](2026-12-25-a-session-is-asked-once-what-it-only-told.md)). That stays. Only the moment moves.

Until now a session ran `bycatch prime --mine --told` when its work was done, or was asked at the end of its turn. After a command an agent has to write again. Some had put their answer into the message with the command, and wrote it a second time after it, though there was nothing to note (issue 411).

Chosen by Claude, not yet confirmed:

- **In Claude Code the question comes beside what the first tool of a session answers.** The agent reads it and the person does not. An agent with nothing to note runs no command and answers once.
- **The command stays for who has something to note,** or has noted something that has no home yet. It says what counts, how to note it and how to put it to the person.
- **With the first tool, because nothing tells which one is the last.** Most sessions use a handful of tools. After the first change would be later, but agents often change files with a shell, and that can't be told from reading them.
- **At the end of a turn the question comes as before** in a session that used no tool the hook sees, and in one whose record has grown by 600 KB since the question. That number is a guess. An early question is far away there. Notes without a home are named at the end as before.
- **After four hours it comes again,** as the old question did.
- **The check of old tasks is no part of the end** and stands before the work ([decision](2026-12-28-old-tasks-near-the-work-are-checked.md)).
- **Codex stays as it was.** Its hook runs only after a change to a file, and nobody has tried there whether a question that comes this early helps.

Turned down:

- To leave the look back out where a session changed nothing. Most sessions that answered twice had changed something small.
- To let a session end without a message when the answer is out. What a person sees in a notification is the last message, and that would hold the notes without the answer.
- To leave the question out of short sessions. It would lose what only the question brings up.

Whether an early question brings up as much as one at the end has not been shown yet.
