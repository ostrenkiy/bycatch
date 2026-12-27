# Old tasks near the work are checked before a session ends

2026-12-28 · Owner: ostrenkiy

An agent may close a task without a question if the code proves it finished, if it is there twice, or if the person or the project's documents have decided against it
([the list stays short](2026-12-27-the-list-stays-short.md)). It heard that only at the start. Agents then read old tasks beside their work that were long finished, and left them in the list. The offer to clean up
the whole list did not make up for it: it needs the person.

Chosen by Claude, within what was decided:

- **At the end of the work, while the agent still knows that part of the project.** The look back before the last message asks for it, so there is no further question and no further message.
- **The tasks it has read, and at most five more** with the titles nearest to its change. Reading the whole list in each session costs too much in a long one.
- **Each against the project as it is now,** not only against the change of the session. Most old tasks were finished by somebody else.
- **What may be closed stays as it was.** Without proof a task stays, and one that Git does not have is marked and not deleted.
- **One line for the person:** what was closed, and what shows it. Nothing about tasks that stay.
- **Only after a session that changed something.** A short answer costs nothing more.
- **For any place:** a folder, a file or a tracker. Nothing is said where no place for tasks is chosen.

What this can cost: some time at the end of a session, and now and then a task that was closed too early. The line names it, so it can be opened again.

The cloud skill, which works without the program, does not have it yet.
