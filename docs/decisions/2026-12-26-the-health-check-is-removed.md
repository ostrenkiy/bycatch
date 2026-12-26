# The health check is removed, and the clean-up stays

2026-12-26 · Owner: ostrenkiy

`bycatch health` read a task list, named what usually goes wrong and gave a score from 0 to 100. An agent reads the tasks and the code
itself, so the command was one thing more to know and to keep working. ostrenkiy chose to take it out and to keep the clean-up, with a shorter guide.

Chosen by Claude, can be changed later:

- **All of it goes:** the command with `--from` and `--closest`, the score, the readers for Backlog.md and Beads, the rules `health-6`, and the
  tools under `corpus/` that ran it over public repositories. The report draft in `corpus/report/` stays.
- **The five closest entries below a note stay** (`sort B-n`): that search is the same code, and sorting uses it.
- **`bycatch health` answers that it is gone** and says what to do instead, because skills of older versions still name it.
- **The clean-up keeps its promises:** one message, nothing without a yes, unproven closings answered one by one, "take back 2".
- **A no is still not remembered:** the next clean-up can propose the same again. To write it on the task was tried and left out, because a
  tracker is read by others, and what a person says in the chat is not meant for them.
- **The guide is about a quarter shorter.** No session has tried the shorter text yet.

This replaces [the health check leads to the few real faults](2026-12-26-the-health-check-leads-to-the-few-real-faults.md) and
[the age of tasks is shown in steps](2026-12-25-the-age-of-tasks-is-shown-in-steps.md). In
[the agent reads the closest tasks](2026-12-25-the-agent-reads-the-closest-tasks.md), [tidying looks into the code first](2026-12-26-tidying-looks-into-the-code-first.md)
and [the brief names the way to tidy](2026-12-26-the-brief-names-the-way-to-tidy.md) only the parts about `health` are over.

**Getting it back:** v0.8.0 is the last version with it: `git show v0.8.0:docs/health.md`, and the code in `internal/health` there.
