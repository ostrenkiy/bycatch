# Bycatch starts no review of finished work

2026-12-26 · Owner: ostrenkiy

A fresh agent sees what the one that wrote a change overlooks. For a few hours Bycatch could ask for such a review at the end of a turn
(`second_look`, `prime --look`, issue 352). No version was released with it, and it is taken out again.

- **The review is there already.** Claude Code and Codex have one of their own. Bycatch only asked for it.
- **One line in a person's own instructions asks for it too,** and they can read and change it. The
  [guide](../getting-started.md#have-finished-work-read-once-more) has that line.
- **What stays with Bycatch** is what the review finds and the change did not cause: the agent notes it like any other leftover.

Take it up again only for something that a line of instructions can't do.
