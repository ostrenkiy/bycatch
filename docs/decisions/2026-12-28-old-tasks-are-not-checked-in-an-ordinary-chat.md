# Old tasks are not checked in an ordinary chat

2026-12-28 · Owner: ostrenkiy

Replaced by [a few old tasks are checked in a session that changes something](2026-12-28-old-tasks-near-the-work-are-checked.md): the reason below did not hold.

Finished tasks stay on a list, because no agent looks for them (issue 409). For a few hours main had a check: a session that changed something got up to three old tasks to look at (#410). It is taken out again before any version had it (issue 415).

The check closed finished tasks, and rightly. But the agent had housekeeping to do beside the person's work. Some turns ended with a line such as "I'm writing up the result now", and the person never got the result. With the check before the work the closing still came after it, and an answer was lost again.

- **An answer that is missing is worse than a finished task that stays.** So an ordinary chat is not sent to look for old tasks, neither at its end nor at its start.
- **What an agent comes across it may still close,** as before: a task that the code proves finished, that is there twice, or that was decided against. It says so.
- **The whole list is tidied in the clean-up** (`bycatch groom`), where the list is what the person asked about.
- **`bycatch sort` still says how to close a task that is a file,** when an agent gives it one.

Not built, for later: a short tidy-up of its own that the person allows once.
