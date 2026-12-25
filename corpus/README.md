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
gives other numbers for it and for the score. Since `health-5` the check names no duplicates and asks no ranker:
`corpus/run` still fills the pairs in, with the old ranker, for the benchmark below. In every case name the version beside every number.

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
- **Measure.** `measure.py RUN BENCH:A-B` for the repositories A to B of a list.

The benchmark of the first report, as it lies under `corpus/local/` on the machine that
made it (lists, clones, runs and labels are not in git, and nothing here can be redone
on another machine without labeling again):

| What | Where |
| --- | --- |
| Lists | `bench-repos.tsv` (lines 1 to 12 tune, 13 to 42 hold out), `heldout2-repos.tsv` (60, hold out), `beads-repos.tsv` (50), `batch2-bmd-repos.tsv` (the other 329 qualifying Backlog.md repositories), `batch2-beads-repos.tsv` (300 more owners), `report-repos.tsv` (the 769 of the report: all of these but the 12 tuning lines; `report-repos-140.tsv` is the list of the first version) |
| Runs | `bench-run`, `heldout2-run`, `beads-run`, `report-run`: rewritten by every `go run ./corpus/run` with the same `-out`; `batch2-bmd-run`, `batch2-beads-run`: the second batch; `emb-bench-run`, `emb-heldout2-run`, `emb-b2-bmd-run`, `emb-b2-beads-run`: the same lists with the embeddings ranker |
| Labels | `bench/benchmark.jsonl` (1,091 pairs), `bench-h2/benchmark.jsonl` (389), `bench-beads/benchmark.jsonl` (20 reported pairs), `bench-emb/benchmark.jsonl` (6 pairs of the `bench-repos.tsv` list that only the embeddings ranker reported), `bench-b2/benchmark.jsonl` (527, the second Backlog.md batch), `bench-b2-beads/benchmark.jsonl` (233 reported pairs of the second Beads batch) |

```
# rerun the check on the labeled repositories (clones are reused, a minute or two)
go run ./corpus/run -list corpus/local/bench-repos.tsv -out corpus/local/bench-run
go run ./corpus/run -list corpus/local/heldout2-repos.tsv -out corpus/local/heldout2-run

# tuning side: choose rules and thresholds here, and only here
python3 corpus/bench/measure.py corpus/local/bench-run corpus/local/bench+corpus/local/bench-emb:1-12

# held-out side: one measurement per frozen detector version
python3 corpus/bench/measure.py corpus/local/bench-run corpus/local/bench+corpus/local/bench-emb:13-42 \
        corpus/local/heldout2-run corpus/local/bench-h2
```

The labeled pool was filled from what the lexical ranker and the other methods proposed.
A detector that reports other pairs gets them listed as "not labeled"; they have to be
labeled (a sheet with `go run ./corpus/bench`, labelers by `LABELING.md`, `merge.py`)
before its precision can be stated, and every duplicate found that way joins the known
duplicates that recall is counted over, for every detector.

## Another ranker

`go run ./corpus/run -ranker embed` runs the same check with an embeddings ranker
(`corpus/embed`) in place of the lexical one. It asks a model server on this machine
(Ollama's `/api/embed`; `-embed-model`, `-embed-strong` and `-embed-body` choose the model,
the cosine line and how much of the description is embedded) and keeps the vectors under
`corpus/local/embed-cache`. The check in the binary cannot use it: nothing under `corpus/`
is linked into `bycatch`, and a test holds that. Give such a run a directory of its own; the
directories named above hold the runs the report is written from.

```
ollama serve &                      # and once: ollama pull nomic-embed-text
go run ./corpus/run -list corpus/local/bench-repos.tsv -ranker embed -embed-strong 0.94 \
       -out corpus/local/emb-bench-run

# a sheet of the pairs this run reports that the pool does not hold, to be labeled
go run ./corpus/bench -run corpus/local/emb-bench-run -out corpus/local/bench-emb \
       -unlabeled corpus/local/bench/benchmark.jsonl -start 5001

# measured against the pool and the pairs labeled since
python3 corpus/bench/measure.py corpus/local/emb-bench-run corpus/local/bench+corpus/local/bench-emb:13-42
```

## A large batch

Labeling whole every pair with similar titles does not scale to hundreds of repositories.
`corpus/bench/lean.py` builds a narrower pool from the full one and an embeddings run,
writes the sheets (`sheet-1-N.jsonl` for a first labeler, `sheet-2-N.jsonl` for a second
who reads the pairs that decide the numbers, `sheet-3-1.jsonl` for a third who reads the
pairs the two split on) and turns the third reader's labels into `adjudicated.jsonl`;
`merge.py` then writes the benchmark as before. Its docstring gives the commands.
`python3 corpus/bench/report_numbers.py` prints most numbers of the report draft from the
runs and labels named above.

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
