# Twenty notes are in view, and the rest sleep

2026-12-25 · Owner: ostrenkiy

When nobody answers for weeks, an inbox fills up. Until now the oldest notes stood first in every list, no note ever
left by itself, and what is still true was out of sight. The owner chose: the 20 notes seen last stay in view,
older ones ask for nothing, stay findable and come back when they fit the work, and nothing is deleted (issue 271).

The details were chosen by Claude and can be changed later:

- **The number is a setting,** `in_view` under `[buffer]`. The preset only mentions it, because an older Bycatch refuses a
  key that it does not know.
- **20 is for all lists together,** by when a note was made. Being noted again does not count yet: nothing tells
  Bycatch so far that two notes are the same.
- **Never asleep** is what a person said something about, what failed or came back, a prepared clean-up, and
  what the session itself noted.
- **What an agent advised to leave out** comes after all others, so it falls asleep first. With 20 notes or fewer nothing sleeps.

**Tried with made-up inboxes:** eight weeks without an answer, 30 rounds each. A good note is still true, there once and more
than a trifle. The three columns on the right assume that an agent sees four of five doubles by itself, which is not built yet;
without that, 69% of the list is good with 20 in view.

| | Old order | 10 in view | 20 | 40 |
| --- | --- | --- | --- | --- |
| Good ones among the first five, 50 notes | 2.2 | 3.9 | 3.9 | 3.9 |
| the same, 300 notes | 1.1 | 3.9 | 3.9 | 3.9 |
| Good ones in the list, 300 notes | | 74% | 73% | 67% |
| Important ones asleep, 50 notes (4.1 in all) | | 2.5 | 1.1 | 0.6 |
| Important ones asleep, 300 notes (14.0 in all) | | 12.4 | 10.8 | 8.3 |

**Tried with the open tasks of ten public projects,** those touched last first: 26% of the first 10 were solved later, 29% of
the first 20, 24% of the first 40. With the oldest first it was 10% of the first 20. These are tasks written by people, not notes of agents.

**What this says.** The order does most of the work, and no number is clearly best. 20 hides clearly less than 10 in a small inbox
and is still short enough to read. **What it does not solve:** in a full inbox most important notes are asleep with
any of these numbers, and a short list looks like a tidy inbox. The owner agreed the same day to three things against that.
Two of them are in:

1. **Every list says how many notes sleep.**
2. **With 20 asleep, the agent tells the person** that they can say "clean up": on two days, and then not for 14 days.
   The inbox remembers when, not the computer: a cloud session is a new machine each time. It is written as a record of a closed session, because
   those are there already and a field of its own would need a new inbox format on every server.

**The third was a mark for serious notes, and it failed its test.** With it an agent marked lost or damaged data, something open to people it
is not for, or a wrong result that nobody notices, and ten such notes at most stood above the newest. Simulated with 300 notes, 14 of them important:

| Important ones marked / others marked by mistake | Important ones in view | Good ones among the first five |
| --- | --- | --- |
| no mark | 3.2 | 3.9 |
| 80% / 3%, ten at most on top | 6.1 | 3.9 |
| 80% / 20% | 5.0 | 3.1 |
| 30% / 18% | 2.5 | 2.9 |

So it helps only if hardly anything else is marked. Fixed before the test: at least 6 in 10 serious notes marked, and at most 1 in 20 others. Nine
sessions of Claude Code (Sonnet 5.6) then worked in made-up projects with known faults, and nobody told them about the mark but Bycatch itself:

| | Serious ones marked | Others marked | Arguable ones marked, counted for neither |
| --- | --- | --- | --- |
| 3 reviews of 24 files | 12 of 13 | 4 of 32 | 5 of 12 |
| 6 small jobs in one file | 3 of 6 | 0 of 5 | |
| Together | 15 of 19 | 4 of 37 (11%) | 5 of 12 |

Too many others were marked, so the mark is not in. Two things to know before somebody tries again. Three of the four mistakes were the same fault, text
put into HTML unescaped, which the list of faults made beforehand did not call serious and which many would. Counted the other way the rest is 1 of 34. But then
the test needs a better list, not a kinder reading of this one. And in the small jobs, which are closer to everyday work, a password in the log was
marked only in two of four sessions. One Claude made the list and read the notes of the small jobs.

A wide mark for "important" is no way out: on 90 public tasks, judged without seeing how the maintainers rate them, it found 9 of the 30 that they call high
and marked 11 of the 60 others.

**Not chosen:** deleting after 30 days, which lost almost half of the important notes. Of the 935 public tasks that were solved later,
373 had been quiet for more than a year. Joining notes by their words, which joined 175 wrong pairs among 300 notes. The most
repeated first, which kept solved ones on top at 2,000 notes. An extra rule that lets a note sleep after 14 days, which changed nothing.
