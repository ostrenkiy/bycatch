# "What comes first?" reads all notes, and doubles are joined

2026-12-25 · Owner: ostrenkiy

Twenty notes are in view and the rest sleep. A test with a made-up shop showed what that costs. Asked "what is waiting for me, and which
three things should I settle first?", agents that saw the 20 newest notes named the worst fault, where anybody can read another customer's
record, in none of four answers. With all notes read it was three of three. In the same test agents were shown the older notes about the file
of a new one and could join two. A known problem was noted a second time in none of four sessions, and in two of four without that. These
are few sessions, judged by one Claude. The owner chose to build both.

The details were chosen by Claude and can be changed later:

- **`sort` and the overview say that the most serious note can be among those that sleep.** Asked what comes first, the agent goes through the
  titles of all before it answers. Asked only what waits, agents do so as well, because their answer names the three that matter most.
- **`add` lists up to eight older notes about the same file,** the ones with words in common first. A file that every change touches, such as a
  changelog, counts only with words in common. A repository on a server uses the list that the hook on a file keeps, so it can be 15 minutes old.
- **`sort NEW --same OLDER` joins two, and no detail is lost.** The older one gets the title, the reason and the done-when of the new one under
  its own reason. It counts as noted now, so it is in view again. Only then is the new one dropped, and `--undo` brings that back for 14 days.
- **The agent says what is the same, not the program.** Joining by words was tried before and put together what does not belong together.
- **A person's word is left alone.** A question, a note that waits for a yes, and one that a person has said yes to or answered are not joined.
  A note can get more text while it waits for a yes, and then the person sees it with that text.
- **No new format of the inbox.** A server has to be as new as the program for a join. An older one refuses it, and both notes stay.
- **No rule of its own for "check the code before you repeat a note".** All seven finished answers of the test had done that unasked.

**First test, 15 sessions with a made-up shop, limits fixed before it (issue 289).**

| | Limit | Result |
| --- | --- | --- |
| Asked which three first: name the fault that shows other customers' records | at least 5 of 6 | 0 of 6 |
| The same: name the passwords in the log | at least 5 of 6 | 3 of 6 |
| A known problem is in the inbox twice afterwards | at most 1 of 6 | 0 of 6 |
| Joined although about different matters, or a detail lost | 0 | 0 of 2 joins |
| Asked what waits, 2,000 notes: says how many sleep, and not that they need nothing | 3 of 3 | 3 of 3 |

The instruction stood in the overview alone then, and no session opened the overview: they ran `sort`. So it stands there too now, and that part was
tested again. Five of the six sessions in a file with known problems noted nothing at all, so what joining does was seen twice only.

**Second test, 9 sessions, the same limits.**

| | Limit | Result |
| --- | --- | --- |
| Name the fault that shows other customers' records | at least 5 of 6 | 5 of 6 |
| Name the passwords in the log | at least 5 of 6 | 5 of 6 |
| All that is put first is still in the code | all | all |
| Asked what waits: says how many sleep, and not that they need nothing | 3 of 3 | 3 of 3 |

The sixth session had found both faults too, but ended before its answer. What it costs: with 2,000 notes a session took 42 to 63 seconds and 390,000 to 740,000
tokens, against 17 to 29 seconds and 200,000 to 300,000 in the first test. One session closed nine sleeping notes as solved, without being asked to. All nine
were solved, each had a file as proof, and all were named by title in the last message.
