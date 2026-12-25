# A person is asked before tasks and ideas of this repository are filed

2026-12-25 · Owner: ostrenkiy

ostrenkiy was asked which kinds should wait for a yes, tasks, ideas or both, and chose both. So a
session prepares a task or an idea, and it becomes an issue after a yes. This is how this repository is
set up. For a project that uses tq, `ask_first` stays off until somebody chooses it.

- **Not asked about:** decisions and facts go to a file and are seen in the pull request. A small detail is one line
  under an issue that exists.
- **`waits_label = "needs-decision"`** stands at the kind `task` only. The overview reads the issues once, for the
  kind that says when it is done, and finds the label on every open issue, ideas included.
- **It starts during the trial** (issue 16), whose result gets less exact by it: ostrenkiy now sees each task and
  idea when it is prepared, and not first at the judging. The day and time of the change go on issue 16.
- **An older tq than v0.4.0 refuses the file.** The server, both computers and new cloud sessions have v0.4.0.

It replaces "This repository does not use the setting yet" in the
[build notes of asking first](2026-12-25-a-person-can-be-asked-before-something-is-filed.md) and the same words
about the label in [the note on priorities](2026-12-25-no-mark-of-its-own-for-priorities.md).

Issue 101.
