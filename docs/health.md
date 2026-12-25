# Backlog health check

`bycatch health` is a linter for backlogs that coding agents write to. It is the same backlog
as before; what changed is who files into it and how fast, and what piles up is what
people already have words for: duplicate tasks, stale tasks, vague one-liners and
abandoned plans. One command reads the backlog of a repository, changes nothing, and
says in a sentence what ails it, with the findings that matter most. A score from 0 to 100 comes last.

In a repository with `.bycatch.rules.toml` it checks the tasks where that file says they are kept. For a
tracker the agent brings the list: [DESIGN.md](DESIGN.md#checks-of-the-tasks-in-their-homes) says how. What
follows is about the stores on this machine.

```
$ bycatch health
Of 6 open items, 1 was started and then left for 14 days and 1 says too little to act on.
backlog.md · backlog · 8 items, 6 open · as of 2026-12-14 · health-5

                    findings   open items   points lost
no criteria                1      1   17%     8.3 of 25
vague                      1      1   17%    11.1 of 20
untouched                  1      1   17%     5.0 of 15
stalled                    1      1   17%    15.0 of 15
same title                 1      2   33%    10.0 of 10
broken links               1      1   17%    10.0 of 10
priority-pile-up           0      0    0%     0.0 of 5

last touched
under a month              4
a month to a year          0
one to three years         1
over three years           0
the oldest, to begin with
2025-01-10          task-4  "Rotate the signing key for webhooks"

top findings
stalled             task-5  "Paginate the audit log endpoint"
                    in progress, unchanged for 195 days (since 2026-06-02)
                    fix: finish it, put it back to open with a note, or close it
…

score 41 of 100, from shares and not from counts: a list that got shorter can score lower
```

It needs no setup: no `bycatch init` and no project file. It reads two kinds of
store today, each through an adapter that turns the store's records into the same
normalized items, so the rules never see a format:

| Store | What is read | How |
| --- | --- | --- |
| Backlog.md | the task files under `backlog/` (or `.backlog/`, or the folder a root `backlog.config.yml` names): `tasks/`, `completed/`, `archive/tasks/`, `drafts/` | files only; the Backlog.md tool is not needed and not run |
| Beads | the committed `.beads/issues.jsonl`, of `bd` or of its Rust port `br` | the file only; `bd` and `br` are not run and no database is opened |

For Beads the file is the data itself for `br` and for `bd` before 0.50, and an export
of the database for `bd` today, which can lag it; `PROBLEMS.md` says what that costs.
With both in one repository, `--store backlog.md` or `--store beads` picks one.

**The seven findings.** "Open" means open or in progress.

| Finding | Rule |
| --- | --- |
| no criteria | an open item with no completion criteria. An item with an open child is not asked for its own: it is done when its children are. |
| vague | title, body and criteria together have fewer than 4 different words that say something: English words such as "the", "thing" and "stuff" are not counted, and in scripts without spaces two characters count as a word |
| untouched | open, and unchanged for a year or more by the store's own dates. One finding for all of them, which names the five oldest as the place to begin |
| stalled | in progress, and unchanged for 14 days or more |
| same title | exactly two open items have one title, and the backlog does not link them. One title on three items or more is a series, such as a weekly report |
| broken links | a parent that is missing, canceled, or done while the item is still open; a dependency that is missing or canceled. A dependency that is done is a dependency met. |
| priority-pile-up | more than a third of the open items that have a priority are at the top one, among at least 10 such items |

All seven are definitions, and none says that two items are the same work. The check makes no
model call and no network call, and the same backlog on the same day gives the same output.
`--as-of DATE` fixes the day.

**How old the tasks are** is shown in four steps: under a month, up to a year, one to three years, and over three. Up to
`health-4` every task that was unchanged for 30 days was a finding, which marked 95% of 8,899 tasks in ten public
projects. How much of each step the projects solved in the 18 months after:

| Last touched | Ten projects the steps were made on | Ten others |
| --- | --- | --- |
| under a month | 30% of 425 | 26% of 492 |
| a month to a year | 20% of 2,123 | 13% of 2,726 |
| one to three years | 8% of 2,908 | 7% of 2,689 |
| over three years | 4% of 3,443 | 4% of 1,431 |

People wrote these tasks. How the tasks of agents age is not measured.

**The closest tasks.** `bycatch health --closest WHAT` names the five open items worded most like one of the list, like a
new one, or, with `all`, like each. They are places to read before somebody calls a task new or the same as another, and no
findings: most are other work. Up to `health-4` the check itself named likely duplicates. In ten public projects 19% of 80 such pairs that
were read were the same work, and it named 7% of 122 duplicates that the maintainers marked. Now an agent reads and judges. On ten
other projects:

| | Result (95% interval) |
| --- | --- |
| the right one is among the five | 81% of 206 (75 to 85) |
| the same without the reports of test robots, which are easy | 77% of 154 (70 to 83) |
| what a Claude named after reading was right | 18 of 21 (65 to 95) |
| of the duplicates it found | 18 of 30 (42 to 75) |

The reading was done by one Claude on 60 tasks, half of them duplicates, and no person checked it. In a real list
duplicates are rarer, so more of what it names will be wrong.

**The score** (`bycatch health --explain` prints this with the numbers in use):

```
rate(kind)  = open items the kind's findings touch / open items
lost(kind)  = weight(kind) × min(1, rate(kind) / full-loss rate(kind))
score       = round(100 × (1 − sum of lost / sum of weights))
```

| Kind | Weight | All of it is lost at |
| --- | --- | --- |
| no criteria | 25 | 50% of open items |
| vague | 20 | 30% |
| untouched | 15 | 50% |
| stalled | 15 | 10% |
| same title | 10 | 20% |
| broken links | 10 | 10% |
| priority-pile-up | 5 | 50% (the items over the allowed third count) |

Rates, not counts: a large backlog does not score worse for being large. It also means that a good
clean-up can lower the score: a made-up shop went from 40 tasks to 21 and from 52 to 50. So the output
leads with a sentence that counts, and the score is for comparing the same list over time. Every point lost
is one kind's share of the open items, shown on its line of the output. A kind that could
not be checked, because the store records no dates, is left out of both sums and the
output says so. A backlog with nothing open scores 100. The weights are a judgement of
what each mess costs the next session that picks up work; they are named `health-5` and
any change to a rule, a threshold or a weight changes that name.

`--json` prints everything: every finding with its ids, reason and fix, each kind's rate
and loss, the ages, and the entries that could not be read as items.

**What others already report.** Backlog.md's own `backlog overview` reports stale tasks
(30 days) and stalled work in progress (14 days), and `backlog doctor` reports duplicate
ids and dependency cycles. Beads has `bd stale`, `bd lint` (missing sections per issue
type, which overlaps with "no criteria"), `bd duplicates` (exact content match) and
`bd find-duplicates` (word overlap or a model). What `bycatch health` adds is one score over
any store, the closest tasks to read with a measured hit rate, and the same rules
whichever tool keeps the files.

**The first run over public backlogs.** `corpus/report/linted-backlogs-draft.md` is a
draft report on 765 public repositories that keep their backlog with Backlog.md or Beads:
the sample, the rates of each finding, the error rate of the duplicate finding, which is gone since `health-5`, and where
the tool was wrong. `corpus/README.md` says how the numbers are produced: the search for
repositories, the runner, the duplicate benchmark and its measurement.

## The ranker, measured

No command uses this ranker any more. It is kept with its measurements, for `corpus/`.

The comparison of two titles is measured apart from any backlog. `make eval` runs the eval in
`internal/rank/eval` and prints recall (paraphrased titles that were found) and the false-positive
rate (unrelated ones that were) for two sets. The development set is the one the rules were tuned on; the
held-out set is the number to quote.

| Set | Recall | False positives | Wrong stops when its tasks are filed one by one, in four orders |
| --- | --- | --- | --- |
| held out | 26.9% (14 of 52) | 0 of 52 | 0 in 157 |
| development | 43.6% (24 of 55) | 0 of 56 | 0 in 175 |

How these numbers came about: three candidate rankers were compared once on the held-out
set, and the winner then had 40.4% recall and a 3.8% false-positive rate. Attacks on it
showed it finding ordinary different work with short titles alike (7 of 40 titles in a
constructed backlog), so it was reworked, and the held-out set was run a second time for
the final numbers above. The held-out set has therefore been seen twice, and the final
rules trade recall for not calling different work the same.
