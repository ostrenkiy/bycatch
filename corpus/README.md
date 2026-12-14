# Corpus: the linter over public backlogs

Four tools, in the order they are used. All of them write under `corpus/local/`, which
git ignores; `corpus/report/` holds what may be committed: the report draft and the
aggregate of its run, numbers only.

| Tool | What it does |
| --- | --- |
| `python3 corpus/find/find.py` | searches GitHub for repositories that keep a backlog in the repository, with one table entry per store, and writes the ranked candidate list; API answers are cached, so a rerun is free (`corpus/find/README.md`) |
| `go run ./corpus/run` | clones the listed repositories (shallow, backlog folders only), runs the check on each, writes per-repository results and the aggregate, whole and per store |
| `go run ./corpus/bench` | from a run, builds the pool of candidate duplicate pairs and a blind labeling sheet (`corpus/bench/LABELING.md` is the labelers' guide); `merge.py` joins the labels |
| `python3 corpus/bench/measure.py` | precision and recall of a run's duplicate findings against the labels, with 95% intervals |

## Runs

`go run ./corpus/run` runs the health check (`tq health`) over a list of public
repositories. It is how the numbers of the report are produced.

```
go run ./corpus/run -list corpus/local/repos.tsv -out corpus/local/run-1
```

- **The list** has one repository per line: the store (`backlogmd` or `beads`), a tab, `owner/name`.
  Further columns are ignored.
- **Clones** are shallow and sparse: one commit, and only the backlog folders are checked
  out. They are made without hooks, prompts or large-file downloads, with a pause between
  two of them.
- **Disk**: a clone is the backlog folders of one commit, a few megabytes for a large
  backlog. Clones are kept and reused by the next run; `-discard` deletes each one as soon
  as its result is written.
- **Ages** are counted to the day of each repository's last commit.
- **Results**: `repos/NNN.json` is the full report of one repository, `summary.tsv` one
  line per repository, `aggregate.json` the median, quartiles and range of each rate
  across the repositories that are large enough to count (by default at least 20 items
  and 10 open ones).

## The duplicate benchmark

- **Sides.** The split is by repository: the repositories used to build and tune the
  check on one side, repositories drawn at random and never tuned on, on the other.
- **Pool.** Per repository: every pair the ranker calls strong, every pair just below
  that line, every pair of very similar titles, and seeded samples of similar bodies,
  siblings, weaker candidates and random pairs. `-full` and `-only` choose the strata.
- **Labels.** `same`, `overlap` or `different`, by labelers that see neither the source of
  a pair nor the ranker's score. Two labelers, or one and a second who re-reads every pair
  called same or overlap and a sample of the rest (`merge.py --check-sheet`); splits go
  to a third reader in `adjudicated.jsonl`. Every label is marked unconfirmed until the
  owner has confirmed a part (`review.md`).
- **Measure.** `measure.py RUN BENCH --repos=A-B` for one side.

What stays out of git: everything under `corpus/local/` — the lists, the clones, the
per-repository results and the labeled pairs. They hold other people's backlog content and the names of their
repositories. Only derived statistics that name no repository, project or person are ever
committed, and nothing is published without the owner's word.
