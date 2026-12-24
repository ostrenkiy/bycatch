# tq has no mark of its own for priorities

2026-12-25 · decided by ostrenkiy · issue 35

The overview for the session that hands out work shows what a person marked in the tracker. tq adds
no mark, neither P1 to P4 nor a "next" of its own. If nothing is marked, the agent suggests one task
and says what goes wrong if it is never done; the person says yes, no, or names another. tq itself
ranks nothing.

**Why.** GitHub, Linear and Jira have statuses or priorities already, and a second mark could
contradict them. Marks also need care: on 24 December 2026 two tasks of this repository were marked as
next, and nobody marked new ones after that. In the study of task lists, 61 of 203 projects with
Backlog.md had more than a third of their prioritized open tasks at the top priority (6 of 185 with
Beads).

**What it costs.** A suggestion can be wrong and may change from day to day, and it is no plan. A file
in Markdown has no place for "next", so there the suggestion is all there is.

**Look again** after about 10 suggestions: if the person turned down about 3 of them, a mark is worth
another talk.

## Chosen while building, by the agent

- On GitHub, "next" is the category `planned` of an issue's status, to which `Todo` belongs, and not the
  name of the status. So the rules file needs no new line. GitHub also moves an issue there when a
  person is assigned to it.
- A pull request that is no draft counts as ready for a person's yes.
