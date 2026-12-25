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
any of these numbers. They come back when an agent works on their file, or when somebody lists all. A clean-up is still needed.

**Not chosen:** deleting after 30 days, which lost almost half of the important notes. Of the 935 public tasks that were solved later,
373 had been quiet for more than a year. Joining notes by their words, which joined 175 wrong pairs among 300 notes. The most
repeated first, which kept solved ones on top at 2,000 notes. An extra rule that lets a note sleep after 14 days, which changed nothing.
