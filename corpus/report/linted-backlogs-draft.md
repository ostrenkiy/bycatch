# We linted 140 backlogs written by coding agents

**Draft, not published.** Numbers are from one run on 15 December 2026 with
`tq health`, rules and detector version `health-3` (commit `acf9788`). The duplicate
labels behind the error rates were proposed by two model labelers and reviewed by a third
model reader. No person checked individual pairs: the owner accepted labeling by models
on 15 December 2026, and the report says so wherever it gives an error rate's source.

`tq health` is a linter for backlogs that coding agents write to. It reads a repository's
backlog, changes nothing, and reports seven kinds of finding by fixed rules, with no model
call and no network call. We ran it over a random sample of public repositories that keep
their backlog in the repository with one of two tools made for coding agents, and counted
what it found. This is what a backlog looks like when agents file into it; the tools are
not the subject, and no repository, project or person is named.

## In short

- **Stale work is the common mess, and it is all or nothing.** In half of the Backlog.md
  backlogs at least 24% of open items had not changed for 30 days; in a quarter of them at
  least 76% had not, and in 19 of the 49 that record dates, none.
- **Whether a task says when it is done differs by tool.** The
  median backlog kept with Backlog.md had 3% of open items without completion criteria;
  the median one kept with Beads had 84%.
- **Duplicates are rare.** The linter reported a likely duplicate in 15 of 78 backlogs,
  never touching more than 12% of a backlog's open items. Looking for duplicates by every
  method we had, in 90 backlogs with 2,588 open items, we found 19 pairs, in 2 backlogs.
- **The duplicate finding is right about one time in three.** Of the 32 pairs it reported
  in the 140 repositories, 11 were the same work (34%, 95% interval 20% to 52%), 8 were
  one task that contains part of the other (25%, 13% to 42%), and 13 were different work
  (41%, 26% to 58%). In the 90 Backlog.md repositories, where misses were measured too, it
  found 5 of the 19 known duplicates (26%, 12% to 49%).
- **A ranker that reads meaning found twice as many, in one backlog.** With a small
  embeddings model in place of the linter's word-based ranker, the same rules found 11 of
  the 19 known duplicates and were right about 11 of the 19 pairs they reported. All six
  duplicates it added are in one repository, and on the 12 repositories used for tuning
  the two rankers did equally well. That is a lead, not a result. The linter as shipped
  uses no model.
- **Vague one-liners are rare** where the tool has a template (6 of 50 backlogs had any),
  and more common where it has not (13 of 28).

The problem we expected, agents filing the same task twice and filing one-liners, is
smaller than we assumed. The problem that is there is ordinary: work that is opened and
never touched again, and work that nobody can check.

## The sample

- **Where the repositories came from.** GitHub code search on 14 December 2026, for the
  files the two tools write: task files and configuration of Backlog.md, and the issue
  export of Beads. Queries over GitHub's limit of 1,000 results were split by file size
  until each part was under it. Code search covers default branches that GitHub has
  indexed and skips forks.
- **What qualified.** Public, not a fork, not archived, not a template or a fixture, the
  backlog's data committed, and at least 20 backlog items. Backlog.md: 827 repositories
  seen, 431 qualify. Beads: 6,175 seen, 2,274 qualify; 2,458 of those seen have a Beads
  folder and no readable issue data, because current versions keep the data in a database
  that is not committed.
- **What was drawn.** 90 Backlog.md repositories at random (two seeded draws, 30 and 60),
  and 50 Beads repositories: 50 owners at random of 1,397, one repository of each, because
  a few owners hold dozens. 140 in all; every one was read without an error.
- **What is counted.** A rate needs open items. 62 of the 140 backlogs had fewer than 10
  open items (23 had none: finished or cleared backlogs), so the rates below are over the
  78 backlogs with at least 20 items and 10 open ones: 50 Backlog.md, 28 Beads, 13,827
  items, 4,586 of them open.
- **As of when.** Each backlog is judged on the day of its repository's last commit, not
  on the day of the run: "untouched for 30 days" means 30 days before someone last worked
  in the repository. Last commits range from July 2025 to December 2026; the median is
  November 2026.

## What the linter looks for

"Open" means open or in progress.

| Finding | Rule |
| --- | --- |
| Likely duplicates | two open items a lexical ranker finds strongly alike, each to no third item, or the only two that carry one title |
| No criteria | an open item with nothing checkable that says when it is done, and no open child |
| Vague | description and criteria together have fewer than 8 words |
| Untouched | open, and unchanged for 30 days or more by the store's own dates |
| Stalled | in progress, and unchanged for 14 days or more |
| Broken links | a parent that is missing, canceled or done while the item is open; a dependency that is missing or canceled |
| Priority pile-up | more than a third of at least 10 prioritized open items at the top priority |

An invented example of each of the first three: "Fix the flaky login test" filed twice a
week apart; "Speed up search" with a description and no statement of how fast is fast
enough; "Clean up" with nothing under the title.

## What it found

Share of a backlog's open items that a kind of finding touches: the median backlog, the
quartiles, the largest share, and how many backlogs have any.

**Backlog.md, 50 backlogs** (2,465 open items; dates present in 49)

| Finding | Median | Quartiles | Largest | Backlogs with any |
| --- | --- | --- | --- | --- |
| Likely duplicates | 0% | 0% to 0% | 10% | 7 |
| No criteria | 3% | 0% to 12% | 100% | 28 |
| Vague | 0% | 0% to 0% | 10% | 6 |
| Untouched | 24% | 0% to 76% | 100% | 30 |
| Stalled | 0% | 0% to 10% | 74% | 23 |
| Broken links | 0% | 0% to 0% | 31% | 6 |
| Priority pile-up | 0% | 0% to 10% | 56% | 16 |

**Beads, 28 backlogs** (2,121 open items; dates present in 27)

| Finding | Median | Quartiles | Largest | Backlogs with any |
| --- | --- | --- | --- | --- |
| Likely duplicates | 0% | 0% to 2% | 12% | 8 |
| No criteria | 84% | 74% to 98% | 100% | 26 |
| Vague | 0% | 0% to 13% | 100% | 13 |
| Untouched | 7% | 0% to 96% | 100% | 15 |
| Stalled | 0% | 0% to 3% | 68% | 10 |
| Broken links | 0% | 0% to 0% | 4% | 4 |
| Priority pile-up | 0% | 0% to 0% | 0% | 0 |

The linter's score (0 to 100, documented in the README) had a median of 80 for Backlog.md
(quartiles 73 to 96) and 64 for Beads (60 to 79). The gap is the criteria finding: a
Backlog.md task has a section for acceptance criteria that agents fill in, and a Beads
issue has a field for them that is usually left empty.

Pooled counts, for scale only, since a few large backlogs dominate them: 2,398 untouched
items, 2,114 without criteria, 448 stalled, 204 vague, 57 with broken links, 31 reported
pairs of likely duplicates. (The error rates below count 32 reported pairs: one is in a
backlog with too few open items to be among the 78.)

## How often the duplicate finding is wrong

The other six findings are definitions: an item either has not changed for 30 days or it
has. A likely duplicate is a judgement, so it was measured.

**The benchmark.** Pairs of open items from 102 public Backlog.md repositories: 12 used
to build and tune the check, and the 90 of the sample, held out. For each repository:
every pair the ranker calls strong, every pair it scores just below that line, every pair
with very similar titles by letter triples, and seeded samples of pairs with similar
descriptions, of children of one parent, of weaker ranker candidates and of random pairs.
1,480 pairs were labeled as the same work, overlapping work or different work, by two
model labelers that saw neither the source of a pair nor the ranker's score. Where both
labeled a pair (583 pairs) they agreed on 96%; a third reader settled the rest. Where one
labeled a pair, a second re-read everything the first called same or overlapping and a
sample of what it called different, and changed none of that sample. A third, stronger
model reader then labeled blind the 159 pairs that decide the numbers: every pair called
same or overlapping, every reported pair called different, and a sample of the rest. It
agreed on 130; the 29 differences were read one by one and 27 were settled its way, most
of them pairs called overlapping that are consecutive steps or different targets. Six more
pairs, which only the embeddings ranker described below reported, were labeled afterwards
by three model readers working apart, who split on one; that makes 1,486.

A reported pair is one of three things: the same work (close one), overlapping work (one
task contains part of the other: merge or link them), or different work (a false alarm).

**On the 90 held-out repositories** (552 labeled pairs: 19 same, 19 overlapping):

| | Reported | Same work | Overlapping | Different | Known duplicates found |
| --- | --- | --- | --- | --- | --- |
| `health-3` | 14 | 5 (36%, 16% to 61%) | 3 (21%, 8% to 48%) | 6 (43%, 21% to 67%) | 5 of 19 (26%, 12% to 49%) |
| `health-2`, the version before | 13 | 4 (31%, 13% to 58%) | 3 | 6 | 4 of 19 (21%, 9% to 43%) |
| The ranker's strong line alone | 21 | 5 (24%, 11% to 45%) | 6 | 10 | 5 of 19 (26%, 12% to 49%) |
| `health-3` with an embeddings ranker | 19 | 11 (58%, 36% to 77%) | 2 (11%, 3% to 31%) | 6 (32%, 15% to 54%) | 11 of 19 (58%, 36% to 77%) |

**On the 50 Beads repositories** every reported pair was labeled the same way, by two
labelers: 18 reported, 6 the same work (33%, 16% to 56%), 5 overlapping, 7 different. What
it missed there was not measured.

Brackets are 95% intervals. They are wide because duplicates are few, and they are
narrower than they should be, because the duplicates are not spread out: all 19 known
duplicates of the held-out side sit in 2 of 90 repositories, 13 of them in one.

**What "known duplicates" means.** Recall is over the duplicates that some method found,
not over all that exist. The 102 random pairs and the 40 sibling pairs of the held-out
side held none. The count is not closed: it was 18 until the embeddings ranker reported
one more, and every rate over it was restated.

**What was tuned.** One rule, on the 12 tuning repositories only: a duplicate is a pair,
not a family. Tasks cut from one template ("clean up module A", "clean up module B" and
dozens more, to invent a series) are each strongly alike to many others; two reports of
one piece of work are alike only to each other. On the tuning side the rule cut reported pairs from 97 to 30 and
lost none of the 5 real duplicates among them. On the held-out side, where such series are
rarer, it removes 7 pairs: 4 different and 3 overlapping.

**What was changed after the held-out side had been seen.** One thing, and it has to be
said plainly. The first measured version, `health-2`, removed 8 pairs there, and the
eighth was a real duplicate: one title filed twice, both copies also alike to a third
task. `health-3` adds an exception for it: a title carried by exactly two open items is a
pair, whatever else the two resemble. The tuning side could not speak for or against it
(its two same-title pairs were reported already, and it reports the same 30 pairs under
both versions), so the rule rests on a judgement, that a linter must not stay silent
about the same title twice, and on one case from the side that was meant to be held out.
Of the 5 duplicates found there, 4 are a clean measurement and the fifth is the case the
exception was written for. The exception let nothing else through: no other pair on the
90 held-out repositories and none on the 50 Beads repositories. In all three sets
together 7 reported pairs have equal titles, and 6 of them are the same work.

**A ranker that reads meaning.** The linter's ranker compares words. Most of what it
misses is one thing said in different words, so the same rules were run once more with a
ranker that compares meaning: `nomic-embed-text`, a small open embeddings model, run on
the same machine, on the titles alone, two items being strongly alike from a cosine of
0.94. That line was chosen on the 12 tuning repositories, where it reports as many pairs
as the word-based ranker (27 against 30), and frozen before the held-out side was run.
This is a comparison made beside the linter: `tq health` uses no model.

- **On the held-out side it found 11 of the 19 known duplicates against 5**, every one
  the word-based ranker found and six more, and 11 of the 19 pairs it reported were the
  same work against 5 of 14.
- **All six it added are in one repository**, the one that holds 13 of the 19 known
  duplicates. In the other, each ranker found 1 of 6.
- **On the tuning side there was no gain**: each ranker found 5 of 11 known duplicates
  there, with 27 and 30 reported pairs. The line is the reason. One of those backlogs
  has 1,121 open items with long series of tasks cut from templates, and the model puts
  1,434 pairs of them at 0.94 or more; a lower line takes in more of everything and finds
  no more duplicates (at 0.88 it also finds 5, among 90 reported pairs). The 6 duplicates
  it misses there all score below the line, from 0.76 up.
- **What it misses on the held-out side**: of the 8 known duplicates it did not report,
  7 score below its line and 1 was withheld by the pair rule. The two rankers report
  mostly different pairs; 6 are reported by both.

One small model, one line, one benchmark: enough to say that reading meaning can find
what words miss in an ordinary backlog, and not enough to say how often.

## Where the tool was wrong

- **Template series.** Before the rule above, most of what the check reported in large
  backlogs was one series of sibling tasks. This was the first thing real data showed.
- **Duplicates it misses.** 14 of the 19 known duplicates were not reported. All 14 score
  below the ranker's strong line: the two reports use different words for one thing
  ("Sidebar goes blank after resize" against "Blank panel when the window shrinks", to
  invent a pair). The embeddings ranker reports 6 of the 14.
- **The same title twice, missed by the first version.** `health-2` dropped a task filed
  twice under one title, because both copies were also strongly alike to a third task.
  `health-3` reports such a pair; see "What was changed after the held-out side had been
  seen".
- **Overlap is not duplication.** A quarter of the reported pairs (8 of 32) are one task
  that contains part of another. Nothing the linter reads tells such a pair from the same
  work, so it reports both under one name and its fix line names both ends: close one as
  a duplicate, or link them if they overlap.
- **False alarms.** 13 of the 32 reported pairs are different work: related tasks with
  nearly the same title, and in one case with the same title.
- **Reading the store.** Four mistakes in reading Backlog.md were found on real backlogs
  and fixed before the final run: board columns for parked work read as in progress;
  finished tasks in the archive read as canceled; a status that says done after a prefix
  not read as done; acceptance sections under headings of a project's own choosing not
  read as criteria. Others of the same kind surely remain.
- **Dates.** Backlog.md records a change only when its own tool makes it. A task edited by
  hand, or by an agent writing the file, looks untouched.
- **A standing checklist is not criteria.** A "Definition of Done" copied into every task
  does not count as that task's completion criteria. Backlogs that rely on it alone show
  up under "no criteria"; that is a choice of ours, and a debatable one.

## What the tools already tell you

Backlog.md's own overview reports stale tasks at 30 days and stalled work at 14, the same
thresholds as here, and its doctor reports duplicate ids and dependency cycles. Beads has
commands for stale issues, for missing sections by issue type (which overlaps with "no
criteria"), for exact-content duplicates and for similar ones. None of this is new as a
feature. What is new here is the count: the same rules over many backlogs and both tools,
and a duplicate finding with a measured error rate.

## Limits

- Public repositories that commit their backlog are not all agent use. Teams that keep the
  backlog in a tracker, or in a database that is not committed, are not here.
- Beads is seen through its committed export, which newer versions write only on request
  and which can lag the database. Records the export leaves out are not counted.
- Only the checked-out branch is read; Backlog.md itself also shows tasks from other
  recent branches.
- Nothing here shows who filed an item. 93% of the qualifying Backlog.md repositories
  carry agent instruction files, so agents work in them; that is as far as the evidence
  goes.
- The duplicate labels were made by models and reviewed by another model, with no person
  checking individual pairs. Where two model labelers saw the same pair they agreed on
  96%, which measures their consistency, not their correctness.
- The duplicate benchmark is Backlog.md only; for Beads only the reported pairs were
  labeled.
- The embeddings comparison is one small model with one line on one benchmark, and its
  gain comes from one repository. It was not run on the Beads sample.

## Reproduce

```
python3 corpus/find/find.py                 # the candidate list (cached GitHub API answers)
go run ./corpus/run -list LIST -out OUT      # shallow, sparse clones; the check; the aggregate
go run ./corpus/bench -run OUT -out BENCH    # the pool of pairs and the labeling sheet
python3 corpus/bench/merge.py BENCH          # labels of two labelers into one benchmark
python3 corpus/bench/measure.py OUT BENCH    # precision and recall with intervals
go run ./corpus/run -ranker embed -list LIST -out OUT2   # the same check with the embeddings ranker
```

`corpus/report/aggregate.json` holds the aggregate of this run. Lists of repositories,
clones, per-repository results and labeled pairs hold other people's content and are not
in the repository.
