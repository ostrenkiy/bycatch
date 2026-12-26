# We linted 765 backlogs written by coding agents

**Draft.** `bycatch health` was removed after v0.8.0, so the texts about the tool have to change before this is used. Numbers are from one run on 15 December 2026 with
`bycatch health`, rules and detector version `health-3` (frozen in commit `acf9788`, run at
commit `9ebad2b`). The duplicate labels behind the error rates were made by model
labelers and settled by model readers. No person checked individual pairs: the owner
accepted labeling by models on 15 December 2026, and the report says so wherever it gives
an error rate's source.

`bycatch health` is a linter for backlogs that coding agents write to. It reads a repository's
backlog, changes nothing, and reports seven kinds of finding by fixed rules, with no model
call and no network call. We ran it over public repositories that keep their backlog in
the repository with one of two tools made for coding agents: nearly every such repository
we could find for one tool, and a random sample for the other. This is what backlogs
look like in repositories where agents work; the tools are not the subject, and no
repository, project or person is named.

## In short

- **Stale work is the common mess.** Of the 200 Backlog.md backlogs that record dates,
  99 had open items unchanged for 30 days by the store's own dates, and in a quarter of
  the 200 that was about 65% of the open items or more. In half of the Beads backlogs it
  was about 60% or more, in a quarter at least 95%, and in 67 of 184 none.
- **Whether a task says when it is done differs by tool.** In more than half of the
  Backlog.md backlogs every open item had completion criteria, and in a quarter about
  20% or more had none. The median backlog kept with Beads had 85% of open items without
  them.
- **Duplicates are rare with one tool and plain with the other.** In Backlog.md backlogs
  the linter reported a likely duplicate in 26 of 203, and searching beyond what it
  reported we found 42 duplicates, in 17 of 415 repositories. In Beads backlogs it reported one in
  43 of 185, and in two backlogs more than half of the open items were tasks filed
  twice, title for title.
- **The duplicate finding is right one time in three, or four in five.** In Backlog.md
  repositories, 15 of the 43 pairs it reported were the same work (35%, 95% interval 22%
  to 50%), 8 were one task that contains part of the other, and 20 were different work;
  it found 15 of the 42 known duplicates (36%, 23% to 51%). In Beads repositories 142 of
  183 reported pairs were the same work (78%, 71% to 83%), and 109 of those are one title
  filed twice. What it misses in Beads was not measured.
- **A ranker that reads meaning found more in one backlog and no more in the rest.**
  With a small embeddings model in place of the linter's word-based ranker, the same
  rules found twice as many duplicates in the first 90 repositories, all of the gain in
  one of them. In the next 325 they found 11 of 23 against 10, with 24 false alarms
  against 14. The linter as shipped uses no model.
- **Vague one-liners** are rare in Backlog.md backlogs (19 of 203 had any) and common in
  Beads ones (88 of 185).

We expected the same task filed twice, and one-liners. With one tool both are rare; with
the other both happen, and the duplicates are mostly the plainest kind, one title filed
twice. The mess that both share is ordinary: work that is opened and then left
unchanged, and work that nobody can check.

## The sample

- **Where the repositories came from.** GitHub code search on 14 and 15 December 2026, for the
  files the two tools write: task files and configuration of Backlog.md, and the issue
  export of Beads. Queries over GitHub's limit of 1,000 results were split by file size
  until each part was under it. Code search covers default branches that GitHub has
  indexed and skips forks.
- **What qualified.** Public, not a fork, not archived, not a template or a fixture, the
  backlog's data committed, and at least 20 backlog items. Backlog.md: 827 repositories
  seen, 431 qualify. Beads: 6,175 seen, 2,274 qualify; 2,458 of those seen have a Beads
  folder and no committed issue data.
- **What was taken.** Backlog.md: every qualifying repository except the 12 that were
  used to build and tune the check, 419 in all, read in two batches: 90 drawn at random
  first, then the other 329. Beads: 350 owners at random of the 1,397 who have a
  qualifying repository with a committed export, one repository of each, because a few
  owners hold dozens; 50 were drawn first, then 300. That is 769 repositories. 765 were
  read: one was gone by the day of the run, and in three the runner found no Backlog.md
  folder in the places it checks out.
- **What is counted.** A rate needs open items. 374 of the 765 backlogs had fewer than 10
  open items (119 had none: finished or cleared backlogs) and 3 more held fewer than 20
  items, so the rates below are over the 388 backlogs with at least 20 items and 10 open
  ones: 203 Backlog.md, 185 Beads, 82,012 items, 20,790 of them open.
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
quartiles, the largest share, and how many backlogs have any. A median of 0% says that
more than half of the backlogs have none.

**Backlog.md, 203 backlogs** (9,607 open items; dates present in 200)

| Finding | Median | Quartiles | Largest | Backlogs with any |
| --- | --- | --- | --- | --- |
| Likely duplicates | 0% | 0% to 0% | 15% | 26 |
| No criteria | 0% | 0% to 20% | 100% | 98 |
| Vague | 0% | 0% to 0% | 91% | 19 |
| Untouched | 0% | 0% to 65% | 100% | 99 |
| Stalled | 0% | 0% to 5% | 93% | 68 |
| Broken links | 0% | 0% to 0% | 31% | 30 |
| Priority pile-up | 0% | 0% to 7% | 61% | 61 |

**Beads, 185 backlogs** (11,183 open items; dates present in 184)

| Finding | Median | Quartiles | Largest | Backlogs with any |
| --- | --- | --- | --- | --- |
| Likely duplicates | 0% | 0% to 0% | 64% | 43 |
| No criteria | 85% | 63% to 96% | 100% | 176 |
| Vague | 0% | 0% to 10% | 100% | 88 |
| Untouched | 60% | 0% to 95% | 100% | 117 |
| Stalled | 0% | 0% to 7% | 82% | 83 |
| Broken links | 0% | 0% to 0% | 100% | 32 |
| Priority pile-up | 0% | 0% to 0% | 27% | 6 |

The linter's score (0 to 100, documented in `docs/health.md`) had a median of 85 for Backlog.md
(quartiles 76 to 97) and 63 for Beads (55 to 73). Most of the gap is the criteria
finding: in a Backlog.md task the section for acceptance criteria is usually filled in,
and in a Beads issue the field for them is usually empty.

Pooled counts, for scale only, since a few large backlogs dominate them: 10,243 items
without criteria, 8,617 untouched, 1,469 stalled, 1,163 vague, 361 with broken links, 223
reported pairs of likely duplicates. (The error rates below count 226 reported pairs:
three are in backlogs with too few open items to be among the 388.)

**What a larger sample changed.** A first version of this report had 140 repositories
and 78 rated backlogs. Its median share of untouched items was 24% for Backlog.md and 7%
for Beads; here it is 0% and 60%. Where about half of the backlogs have no such items
and many of the rest have mostly such items, the median falls on one side or the other
with the sample. The count of backlogs with any moved far less, and that is the figure
to read first.

## How often the duplicate finding is wrong

The other six findings follow from what the store records: by its dates an item either
has not changed for 30 days or it has. Where they are wrong, the store was read wrongly
or records too little, which "Where the tool was wrong" lists. A likely duplicate is a
judgement, so it was measured. A reported pair is one of
three things: the same work (close one), overlapping work (one task contains part of the
other: merge or link them), or different work (a false alarm).

**The labeled pairs.** 2,266 pairs of open items, each pair from one repository, labeled
as the same work, overlapping work or different work by model labelers that saw neither
the source of a pair nor a ranker's score. They come in three sets.

- **The first Backlog.md set: 1,486 pairs** from 102 repositories, the 12 used to build
  and tune the check and the first 90 of the sample. For each repository: every pair the
  ranker calls strong, every pair it scores just below that line, every pair with very
  similar titles by letter triples, and seeded samples of pairs with similar descriptions,
  of children of one parent, of weaker ranker candidates and of random pairs. Two
  labelers agreed on 96% of the 583 pairs that two of them saw; a third reader settled
  the rest. A
  stronger model then labeled blind the 159 pairs that decide the numbers and agreed on
  130; of the 29 differences 27 were settled its way, most of them pairs called
  overlapping that are consecutive steps or different targets.
- **The second Backlog.md set: 527 pairs** from the 325 that were read of the other 329
  repositories, a narrower net chosen from what the first set had shown. Every pair either ranker reports; of the
  pairs with similar titles or a score just below the line, those that an embeddings
  model also puts at a cosine of 0.80 or more (in the first set that kept 16 of the 17
  duplicates those two kinds held), at most 20 of a kind in one repository; 40 pairs with
  similar descriptions and 60 random ones. One labeler read all of them. A second read
  blind every pair the first called the same or overlapping, every reported pair called
  different and 60 of the rest: 161 pairs, agreeing on 91%. A third settled the 14 they
  split on. The stronger model was not used on this set.
- **Beads: 253 pairs**, the pairs reported there and few others: 20 from the first 50
  repositories, by two labelers, and 233 from the other 300, by one labeler, with a
  second reading blind every pair called different or overlapping and 60 of those called
  the same. They agreed on 94% of 130, and a third settled 8. The two rankers report 205
  of the 233 between them; the rest were reported before a reading mistake was fixed, or
  are strong pairs the pair rule withholds.

**Backlog.md repositories.** "Words" is the linter as it ships; "meaning" is the same
rules over an embeddings model, described further down.

| Repositories | Ranker | Reported | Same work | Overlapping | Different | Known duplicates found |
| --- | --- | --- | --- | --- | --- | --- |
| first 90 | words | 14 | 5 (36%, 16% to 61%) | 3 | 6 | 5 of 19 (26%, 12% to 49%) |
| first 90 | meaning | 19 | 11 (58%, 36% to 77%) | 2 | 6 | 11 of 19 (58%, 36% to 77%) |
| next 325 | words | 29 | 10 (34%, 20% to 53%) | 5 | 14 | 10 of 23 (43%, 26% to 63%) |
| next 325 | meaning | 35 | 11 (31%, 19% to 48%) | 0 | 24 | 11 of 23 (48%, 29% to 67%) |
| all 415 | words | 43 | 15 (35%, 22% to 50%) | 8 (19%, 10% to 33%) | 20 (47%, 33% to 61%) | 15 of 42 (36%, 23% to 51%) |
| all 415 | meaning | 54 | 22 (41%, 29% to 54%) | 2 (4%, 1% to 13%) | 30 (56%, 42% to 68%) | 22 of 42 (52%, 38% to 67%) |

**Beads repositories.** Only reported pairs were labeled, so there is no last column.

| Repositories | Ranker | Reported | Same work | Overlapping | Different |
| --- | --- | --- | --- | --- | --- |
| first 50 | words | 18 | 6 (33%, 16% to 56%) | 5 | 7 |
| next 300 | words | 165 | 136 (82%, 76% to 87%) | 6 | 23 |
| next 300 | meaning | 168 | 128 (76%, 69% to 82%) | 1 | 39 |
| all 350 | words | 183 | 142 (78%, 71% to 83%) | 11 (6%, 3% to 10%) | 30 (16%, 12% to 22%) |

In the 300, 35 backlogs had a reported pair: 23 of them had a real duplicate among their
pairs and 9 had nothing but false alarms. Two backlogs hold 69 of the 165 pairs: in each,
dozens of tasks were filed twice under the same titles, which is 64% and 55% of their
open items. Without those two, 67 of 96 pairs are the same work (70%, 60% to 78%). In the first 50 it was 6 of 18: a sample of 50 said one in three, and
the larger one says more.

**One title on two open items is a duplicate.** Of 117 reported pairs with word-for-word
equal titles, 116 were the same work: 7 of 8 in Backlog.md repositories and all 109 in
Beads ones. They are 109 of the 142 real duplicates reported in Beads.

Brackets are 95% intervals. They are narrower than they should be, because duplicates
come in clusters: the 42 known duplicates of the Backlog.md repositories sit in 17 of
them, 13 in one.

**What "known duplicates" means.** Recall is over the duplicates that some method found,
not over all that exist, and the second set was searched with a narrower net than the
first. The 162 random pairs and the 40 pairs of children of one parent that were labeled
held none.

**What was tuned.** One rule, on the 12 tuning repositories only: a duplicate is a pair,
not a family. Tasks cut from one template ("clean up module A", "clean up module B" and
dozens more, to invent a series) are each strongly alike to many others; two reports of
one piece of work are alike only to each other. On the tuning side the rule cut reported
pairs from 97 to 30 and lost none of the 5 real duplicates among them. It has a price
that the tuning side did not show. In the 325 repositories it had never seen, it withheld
27 of the 56 pairs the ranker called strong: 21 different work, 2 overlapping, and 4 real
duplicates. Without it the linter would have found 14 of the 23 there and been right
about one pair in four.

**What was changed after the first 90 had been seen.** One thing. The first measured
version, `health-2`, withheld one real duplicate there: one title filed twice, both
copies also alike to a third task. `health-3` adds an exception: a title carried by
exactly two open items is a pair, whatever else the two resemble. The tuning side could
not speak for or against it, so the rule was written for a case from the side that was
meant to be held out, and of the 5 duplicates found in the first 90, 4 are a clean
measurement. The repositories read afterwards are a clean test of it: the exception
alone reported 1 pair in the 325 Backlog.md repositories and 4 in the 300 Beads ones,
and all 5 are the same work.

**A ranker that reads meaning.** The linter's ranker compares words, and most of what it
misses is one thing said in different words. So the same rules were run with a ranker
that compares meaning: `nomic-embed-text`, a small open embeddings model, run on the
same machine, on the titles alone, two items being strongly alike from a cosine of 0.94.
That line was chosen on the 12 tuning repositories, where it reports as many pairs as
the word-based ranker (27 against 30) and finds as many of the known duplicates (5 of
11 each), and it was frozen before any other repository was run. This is a comparison
made beside the linter: `bycatch health` uses no model.

- **In the first 90 it found 11 of the 19 known duplicates against 5**: every one the
  word-based ranker found and six more. All six are in one repository, the one that
  holds 13 of the 19.
- **In the next 325 the gain was gone.** It found 11 of 23 against 10: 8 that both
  found, 3 of its own, and it missed 2 that the words found. It reported 35 pairs
  against 29, and 24 of them were different work against 14.
- **In Beads repositories it did worse**: 128 of its 168 pairs were the same work and
  39 were different work, against 136 and 23 of 165.
- **It proposed nothing new.** In the 325, none of the pairs that this ranker alone had
  put forward for labeling was a duplicate. The 3 it found and the words did not were in
  the pool already: two for their similar titles, and one that the word-based ranker
  also calls strong and the pair rule withholds.

One small model and one line. On this evidence it trades a few duplicates found for
more false alarms, and the first result was one repository's.

## Where the tool was wrong

- **Template series.** Before the pair rule, most of what the check reported in large
  backlogs was one series of sibling tasks. This was the first thing real data showed.
- **Duplicates it misses.** 27 of the 42 known duplicates in Backlog.md repositories were
  not reported. 23 score below the ranker's strong line; those of the first set are two
  reports that use different words for one thing ("Sidebar goes blank after resize"
  against "Blank panel when the window shrinks", to invent a pair), and those of the
  second were not looked at one by one. 4 were withheld by the pair rule.
- **Overlap is not duplication.** 8 of the 43 pairs reported in Backlog.md repositories
  and 11 of the 183 in Beads ones are one task that contains part of another. Nothing the
  linter reads tells such a pair from the same work, so it reports both under one name
  and its fix line names both ends: close one as a duplicate, or link them if they
  overlap.
- **False alarms.** 20 of the 43 pairs reported in Backlog.md repositories and 30 of the
  183 in Beads ones are different work. In the first set these were related tasks with
  nearly the same title.
- **Reading the store.** Each larger run found mistakes in how a store was read, and
  they were fixed before the final run. In Backlog.md: board columns for parked work
  read as in progress; finished tasks in the archive read as canceled; a status that
  says done after a prefix not read as done; acceptance sections under headings of a
  project's own choosing not read as criteria. In Beads: criteria written inside a
  description not read; in one backlog more than 2,300 steps of the tool's own workflow
  machinery read as open tasks; in the same backlog the records that track a task's delivery read
  as that task filed twice. Others of the same kind surely remain.
- **Criteria in another language.** A section of completion criteria is known by its
  heading, and the headings the linter knows are English. At least two Backlog.md
  backlogs written in other languages show up under "no criteria" for that reason.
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
- The Backlog.md part is nearly every qualifying repository that code search shows; the
  Beads part is a sample, 350 owners of 1,397.
- Beads is seen through its committed export, which newer versions write only on request
  and which can lag the database. Records the export leaves out are not counted.
- Only the checked-out branch is read; Backlog.md itself also shows tasks from other
  recent branches.
- Nothing here shows who filed an item. 93% of the qualifying Backlog.md repositories
  carry agent instruction files, so agents work in them; that is as far as the evidence
  goes.
- The duplicate labels were made by models, with no person checking individual pairs.
  Two model readers agreed on 85% to 96% of the pairs both saw, the lowest on a set of
  20, which measures their consistency, not their correctness.
- The labels of the second batch, 760 of the 2,266 pairs and most of the reported ones
  (29 of 43 and 165 of 183), were not reviewed by the stronger model that reviewed the
  first. That review agreed with 130 of 159 labels; it moved 17 pairs from overlapping
  to different work, 7 from the same work to overlapping and 3 the other way. So the
  later sets may count somewhat too many pairs as overlapping and as the same work.
- For Beads only the reported pairs were labeled: how often a reported pair is right is
  measured there, how many duplicates go unreported is not.
- The embeddings comparison is one small model with one line.

## Reproduce

The duplicate tools (`corpus/bench`, `-ranker`) are in v0.6.0 and were removed after it.

```
python3 corpus/find/find.py                 # the candidate list (cached GitHub API answers)
go run ./corpus/run -list LIST -out OUT      # shallow, sparse clones; the check; the aggregate
go run ./corpus/bench -run OUT -out BENCH    # the pool of pairs and the labeling sheet
python3 corpus/bench/lean.py pool ...        # the narrower pool of a large batch, and its sheets
python3 corpus/bench/merge.py BENCH          # labels of several readers into one benchmark
python3 corpus/bench/measure.py OUT BENCH    # precision and recall with intervals
go run ./corpus/run -ranker embed -list LIST -out OUT2   # the same check with the embeddings ranker
python3 corpus/bench/report_numbers.py       # most numbers above, from the runs and the labels
```

The last script does not print these: how often the labelers agreed, the random pairs, the pairs that
the pair rule withheld, the figures of the tuning side, how many repositories were seen and qualified, and
the shares and counts given for single backlogs.

`corpus/report/aggregate.json` holds the aggregate of this run. Lists of repositories,
clones, per-repository results and labeled pairs hold other people's content and are not
in the repository.
