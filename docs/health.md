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
Of 6 open items, 2 look like the same work as another and 1 was started and then left for 14 days.
backlog.md · backlog · 8 items, 6 open · as of 2026-12-14 · health-4

                    findings   open items   points lost
likely duplicates          1      2   33%    25.0 of 25
no criteria                1      1   17%     6.7 of 20
vague                      1      1   17%     8.3 of 15
untouched                  1      1   17%     5.0 of 15
stalled                    1      1   17%    10.0 of 10
broken links               1      1   17%    10.0 of 10
priority-pile-up           0      0    0%     0.0 of 5

top findings
likely duplicates   task-1 ~ task-2  "Fix the flaky login test on CI"
                    look like the same work: same title
                    fix: close one as a duplicate, or link them if they overlap
stalled             task-5  "Paginate the audit log endpoint"
                    in progress, unchanged for 195 days (since 2026-06-02)
                    fix: finish it, put it back to open with a note, or close it
…

score 35 of 100, from shares and not from counts: a list that got shorter can score lower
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
| likely duplicates | two open items the duplicate ranker finds strongly alike, each of them to no third item. Tasks cut from one template are alike in families, not in pairs, and are left out as a series; the only two open items that carry one title are a pair whatever else they are alike to. A pair the backlog itself links (parent and child, an item and its dependency) is not a finding either. |
| no criteria | an open item with no completion criteria. An item with an open child is not asked for its own: it is done when its children are. |
| vague | title, body and criteria together have fewer than 4 different words that say something: English words such as "the", "thing" and "stuff" are not counted, and in scripts without spaces two characters count as a word |
| untouched | open, and unchanged for 30 days or more by the store's own dates |
| stalled | in progress, and unchanged for 14 days or more |
| broken links | a parent that is missing, canceled, or done while the item is still open; a dependency that is missing or canceled. A dependency that is done is a dependency met. |
| priority-pile-up | more than a third of the open items that have a priority are at the top one, among at least 10 such items |

Findings are likely, not certain: a likely duplicate is a pair that looks like the same
work to a lexical ranker, not a confirmed one. Measured on public
backlogs that the check was not tuned on (one rule was written for a case among the first
90 of them), it depends on the store. In 415
Backlog.md repositories 15 of the 43 pairs it reported were the same work (35%, 95%
interval 22% to 50%), 8 were one task that contains part of the other, and 20 were
different work; it found 15 of the 42 duplicates that any method found (36%, 23% to 51%).
In 350 Beads repositories 142 of the 183 pairs it reported were the same work (78%, 71%
to 83%), most of them one title filed twice; what it misses there was not measured. In a
comparison made outside the binary, the same rules over a small embeddings model found
more duplicates in one repository of the first 90 and no more in the 325 read last
(`DECISIONS.md`, "The second batch"). The other six findings are
definitions and have no error rate of that kind. The check makes no
model call and no network call, and the same backlog on the same day gives the same output.
`--as-of DATE` fixes the day.

**The score** (`bycatch health --explain` prints this with the numbers in use):

```
rate(kind)  = open items the kind's findings touch / open items
lost(kind)  = weight(kind) × min(1, rate(kind) / full-loss rate(kind))
score       = round(100 × (1 − sum of lost / sum of weights))
```

| Kind | Weight | All of it is lost at |
| --- | --- | --- |
| likely duplicates | 25 | 20% of open items |
| no criteria | 20 | 50% |
| vague | 15 | 30% |
| untouched | 15 | 50% |
| stalled | 10 | 10% |
| broken links | 10 | 10% |
| priority-pile-up | 5 | 50% (the items over the allowed third count) |

Rates, not counts: a large backlog does not score worse for being large. It also means that a good
clean-up can lower the score: a made-up shop went from 40 tasks to 21 and from 52 to 50. So the output
leads with a sentence that counts, and the score is for comparing the same list over time. Every point lost
is one kind's share of the open items, shown on its line of the output. A kind that could
not be checked, because the store records no dates, is left out of both sums and the
output says so. A backlog with nothing open scores 100. The weights are a judgement of
what each mess costs the next session that picks up work; they are named `health-4` and
any change to a rule, a threshold or a weight changes that name.

`--json` prints everything: every finding with its ids, reason and fix, each kind's rate
and loss, the entries that could not be read as items, and every pair the ranker proposed,
strong or not.

**What others already report.** Backlog.md's own `backlog overview` reports stale tasks
(30 days) and stalled work in progress (14 days), and `backlog doctor` reports duplicate
ids and dependency cycles. Beads has `bd stale`, `bd lint` (missing sections per issue
type, which overlaps with "no criteria"), `bd duplicates` (exact content match) and
`bd find-duplicates` (word overlap or a model). What `bycatch health` adds is one score over
any store, likely duplicates by a ranker with a measured error rate, and the same rules
whichever tool keeps the files.

**The first run over public backlogs.** `corpus/report/linted-backlogs-draft.md` is a
draft report on 765 public repositories that keep their backlog with Backlog.md or Beads:
the sample, the rates of each finding, the error rate of the duplicate finding and where
the tool was wrong. `corpus/README.md` says how the numbers are produced: the search for
repositories, the runner, the duplicate benchmark and its measurement.

## The ranker, measured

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
