# Corpus: the linter over public backlogs

Two tools, in the order they are used. Both write under `corpus/local/`, which
git ignores; `corpus/report/` holds what may be committed: the report draft and the
aggregate of its run, numbers only.

| Tool | What it does |
| --- | --- |
| `python3 corpus/find/find.py` | searches GitHub for repositories that keep a backlog in the repository, with one table entry per store, and writes the ranked candidate list; API answers are cached, so a rerun is free (`corpus/find/README.md`) |
| `go run ./corpus/run` | clones the listed repositories (shallow, backlog folders only), runs the check on each, writes per-repository results and the aggregate, whole and per store |

## Runs

`go run ./corpus/run` runs the health check (`bycatch health`) over a list of public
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

The report was measured with the rules `health-3`. Since `health-4` "vague" is judged by the title too, so a new run
gives other numbers for it and for the score. Since `health-5` the check names no likely duplicates.
In every case name the version beside every number.

## The duplicate benchmark

It measured the ranker that named likely duplicates, and was removed with it
([decision](../docs/decisions/2026-12-25-the-agent-reads-the-closest-tasks.md)). v0.6.0 is the last version that has the tools
(`corpus/bench`, `corpus/embed`) and says here which lists, runs and labels under `corpus/local/` belong to them. To repeat a
number of the report draft, check that version out. Keep `corpus/local/`: it is not in git, and the labels can't be made again
without reading every pair again.

## Before believing a number

What the runs of December 2026 taught:

- **Look at the outliers first.** Each of the first three rounds found mistakes in reading a store
  that no fixture had shown. A backlog where one finding touches 60% or more of the open items is
  either a real mess or a reading mistake.
- **Count the repositories a result sits in.** An embeddings ranker led by 11 to 5 on the first 90
  repositories, all of it in one of them; on 325 more it was 11 to 10.
- **A median over a few dozen backlogs is no headline.** With 78 rated backlogs the median share of
  untouched items was 24% for Backlog.md and 7% for Beads; with 388 it was 0% and 60%.
- **Round from the unrounded value** in `aggregate.json`. The runner prints one decimal already:
  12.48% is printed as 12.5% and would then become 13%.
- **Copy a run directory before a rerun overwrites it.** Comparing two versions pair by pair needs both.

What stays out of git: everything under `corpus/local/` — the lists, the clones, the
per-repository results and the labeled pairs. They hold other people's backlog content and the names of their
repositories. Only derived statistics that name no repository, project or person are ever
committed, and nothing is published without the owner's word.
