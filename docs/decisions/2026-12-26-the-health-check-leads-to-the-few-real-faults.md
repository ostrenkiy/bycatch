# The health check leads to the few real faults: the rules `health-6`

2026-12-26 · Owner: ostrenkiy

> **Replaced on 2026-12-26:** `bycatch health` is gone. [The health check is removed](2026-12-26-the-health-check-is-removed.md) says why.

In a list whose tasks never say when they are done, the check printed that once for each task, and the two that somebody had begun and left
did not show. In a project without a chosen place it ended in an error that led nowhere (issues 346 and 348).

Chosen by Claude, and can be changed later:

- **What most tasks lack is one finding.** It holds for "no criteria" from 10 such tasks on, if they are more than half of the open ones. The
  score stays the same, because it counts tasks and not findings.
- **The report names the pairs worded most alike,** one for every five open tasks and 20 at most, in lists of 10 to 200. They are places to read
  and no findings, and they don't count in the score. In twelve lists of 80 to 100 tasks from six public projects, 35 of 54 known doubles were among
  about 17 pairs for each list. So five of six pairs are other work. The number of pairs was chosen on these same lists, so expect less elsewhere.
- **In long lists no pair is named.** There the best pairs held few of the known doubles. `--closest` still works.
- **Where Bycatch cannot read the tasks, the error shows how to bring them,** with a line to copy.

[The agent reads the closest tasks](2026-12-25-the-agent-reads-the-closest-tasks.md) stays true: no check says that two tasks are the same.
