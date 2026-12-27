# A task that Git does not have yet is never deleted

2026-12-27 · Owner: ostrenkiy

An agent closes a task by itself if it is finished, there twice or decided against ([the list stays short](2026-12-27-the-list-stays-short.md)). In a tracker a closed task can be opened again. In a
file, agents close a task by deleting it. That can be undone only if the task was committed before.

So an agent never deletes a task that is not committed to Git. It marks it as closed where it stands. This also holds for a place that is in no repository at all. A committed task may still be
deleted, as before.

It is a sentence to the agent, in the brief that every session starts with and in the skill for the cloud, where there is no brief. The program does not check it, because Bycatch does not see what an agent does in a list with its own tools. A clean-up needs no new
words: it closes instead of deleting in a tracker, and keeps the old text where nothing else does.
