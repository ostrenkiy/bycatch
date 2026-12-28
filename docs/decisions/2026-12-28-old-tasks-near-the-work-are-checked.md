# A few old tasks are checked before a session ends

2026-12-28 · Owner: ostrenkiy

An agent may close a task without a question if the code proves it finished, if it is there twice, or if the person or the project's documents have decided against it
([the list stays short](2026-12-27-the-list-stays-short.md)). It heard that only at the start, and finished tasks stayed on the list. The offer to clean up the whole list did not make up for it: it needs the person.

A sentence at the end that asked the agent to look for old tasks near its work was tried first, and it did not look. The sentence stood behind one that says to search for nothing new, and it left the finding to an agent that was done.

Chosen by Claude, within what was decided:

- **The program names the tasks,** with the first lines of each, before the rest of the look back. The agent only has to check them against the project as it is now.
- **At most three in a session, those nearest to its change first.** The agent says in a few words what it changed.
- **What was named rests for 60 days, and others fill the places.** A task often describes a complaint in words that no code has, so words alone would never find it. This way each task has its turn, and then there is quiet.
- **What may be closed stays as it was.** Without proof a task stays, and one that Git does not have is marked and not deleted.
- **The person hears what was closed and what shows it.** Nothing about tasks that stay.
- **Only after a session that changed something.** Without words on the change nothing is named.
- **For any place.** The program reads folders and files. In a tracker the agent searches itself and reads at most three.

What this can cost: some time at the end of a session, and now and then a task that was closed too early. The message names it, so it can be opened again. A task that was named and not checked waits 60 days for its next turn.

The cloud skill, which works without the program, does not have it yet.
