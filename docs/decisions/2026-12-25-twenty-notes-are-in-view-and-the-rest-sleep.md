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
any of these numbers, and a short list looks like a tidy inbox. The owner agreed the same day to three things against that:

1. **An agent marks a serious note, and it stays on top.** Serious is lost or damaged data, something open to people it is not for, or a result
   that is wrong and nobody notices. Ten at most stand above the newest notes.
2. **Every list says how many notes sleep,** and how many of them are serious.
3. **With 20 asleep, the agent tells the person** that they can say "clean up": on two days, and then not for 14 days.
   The inbox remembers when, not the computer: a cloud session is a new machine each time. It is written as a record of a closed session, because
   those are there already and a field of its own would need a new inbox format on every server.

**Why the mark is narrow.** The same inboxes with 300 notes, 14 of them important, 20 in view:

| Important ones marked / others marked by mistake | Important ones in view | Good ones among the first five |
| --- | --- | --- |
| no mark | 3.2 | 3.9 |
| 80% / 3%, ten at most on top | 6.1 | 3.9 |
| 80% / 20% | 5.0 | 3.1 |
| 30% / 18% | 2.5 | 2.9 |

One Claude judged 90 public tasks without seeing how the maintainers rate them. "Important" in a wide sense found 9 of the 30 that they
call high and marked 11 of the 60 others, 18%: worse than no mark. The narrow meaning marked 2 of the 60, and only 3 of the 30. So the mark is no
measure of importance. It is for the few notes that must not be lost, and the clean-up is for the rest. Without the limit
of ten, solved notes that are marked stay on top: at 2,000 notes only 70% of the list was still true, against 92% without a mark.

The mark is a word at the start of the reason, so nothing changes for an inbox on an older server. It is no priority for tasks: those stay
with the tracker. **Not known yet:** how many serious notes real agents mark.

**Not chosen:** deleting after 30 days, which lost almost half of the important notes. Of the 935 public tasks that were solved later,
373 had been quiet for more than a year. Joining notes by their words, which joined 175 wrong pairs among 300 notes. The most
repeated first, which kept solved ones on top at 2,000 notes. An extra rule that lets a note sleep after 14 days, which changed nothing.
