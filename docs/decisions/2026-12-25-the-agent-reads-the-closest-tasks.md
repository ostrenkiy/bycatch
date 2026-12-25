# The agent reads the closest tasks, and no check names doubles

2026-12-25 · Owner: ostrenkiy

`bycatch health` named pairs that are likely the same work. On ten real public projects 19% of 80 pairs that were read were the same, and
7% of 122 duplicates that the maintainers marked were named. The owner said yes to giving the agent the five closest tasks to
read instead (issue 267).

The details were chosen by Claude and can be changed later:

- **`health --closest`** names five items for one of the list, for a new title, or for all. `sort B-n` shows the same for a note.
- **Places to read, no findings.** They cost no points and stand under no heading of what is wrong. The guide of a clean-up says to
  open them before two tasks are joined.
- **Another ranker.** The old one compared titles only and was built to accuse seldom. The new one reads the texts too, because two people
  report one matter under different titles (`internal/rank/closest.go`).
- **One title twice stays a finding,** because it is a fact and no guess.
- **The old ranker is removed,** with its evals, the duplicate benchmark and the embeddings ranker under `corpus/`: no command asked it
  any more. The owner said yes on the same day. v0.6.0 is the last version that has them.

**Measured.** The limits were written down before. The ranker was built on the ten projects of the first test and tried once on ten others,
with at most 60 duplicates of each. The list was that of 1 July 2025, with the new report put into it.

| 206 duplicates of the ten other projects | Before | Now |
| --- | --- | --- |
| the right one is first | 41% | 66% |
| it is among the first five | 64% | 81% |
| the check named the pair itself | 7% | names none |

Then one Claude read 60 tasks with their five, 30 of them duplicates, without knowing which. It named 21, of which 18 were right (86%, 65 to 95),
and found 18 of the 30 (60%, 42 to 75). The limit for "better" was 70% right and 40% found.

**What this does not say.** No person checked the reading. Half of the tasks were duplicates; in a real list they are rarer, so more of what
an agent names will be wrong. 52 of the 206 are reports of test robots, which are easy; without them it is 77% instead of 81%. The tasks
were written by people and not by agents.
