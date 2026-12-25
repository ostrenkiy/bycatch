# A clear title is not vague: the rules `health-4`

2026-12-25 · Owner: ostrenkiy

`health-3` called an item vague when fewer than 8 words stood beside its title. A short task with a clear title was
called vague too: 31 of 40 in a made-up shop. A wrong finding costs more trust than a missed one. So the title counts now,
and an item is vague when title, text and criteria together have fewer than 4 different words that say something
(issue 192). Chosen by Claude, can be changed later.

- **Words that say nothing** are a short English list: "the", "please", "thing", "stuff". Other languages have no list,
  so fewer vague items are found there and none is wrongly accused for it.
- **Chinese, Japanese, Thai** and other scripts without spaces: two characters count as a word. Before, a sentence was one word.
- **Weights and all other rules stay.** The backlog report keeps `health-3`, the version it was measured with.

**Measured** on open public issues found with GitHub's search, in eight languages, at most two for each project,
all with fewer than 8 words beside the title, so `health-3` calls every one vague. Claude read and labelled them; no person
checked the labels. Doubtful ones are left out.

| | Clear, wrongly called vague | Vague, found |
| --- | --- | --- |
| The first 119 issues, used to choose the rule: `health-3` | 73 of 73 | 46 of 46 |
| the same, `health-4` | 4 of 73 | 29 of 46 |
| 120 other issues, labelled before the rule was tried on them: `health-3` | 101 of 101 | 19 of 19 |
| the same, `health-4` | 5 of 101 | 10 of 19 |
| The made-up shop, 40 tasks: `health-3`, then `health-4` | 30, then 0 | 1 of 1 both times |

After the second set was read, one thing was added: a word counts once. It changed one item there. What is wrongly called
vague are titles of two or three words, such as "Create PDF button". What is missed are full sentences that say nothing,
such as "Fehler aus den Tests beheben" (fix the errors from the tests). Counting words cannot see that, and Bycatch makes no model call. Not chosen: a limit
of 3 words, which finds clearly fewer vague ones, and 5, which accuses more than twice as many clear ones.
