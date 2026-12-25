# A session is asked once what it told the person and did not note

2026-12-25 · Owner: ostrenkiy

ostrenkiy decided on 2026-12-25 (issue 109), after an idea that stood only in a reply was lost:

- **The hook asks the agent once in a session, whether or not it noted something,** and what it notes waits for
  the person with the agent's advice. This is part of v1.
- **In a session that goes on it asks again after four hours** (decided the same day, after the first build).
- **A question window** comes right after v1.
- **There is no limit on the number of ideas,** neither for noting nor for asking. Quality has to come from the
  question.
- **This repository switches it on after 5 January 2027,** so that the trial (issue 16) stays clean.

Chosen by Claude while building it, not yet confirmed:

- **`ask_told` under `[buffer]`, on in the preset and off in a file without the line.** So nothing changes in a
  project until somebody adds it. A tq from before the key refuses the file.
- **The agent judges what counts.** Looking for phrases such as "haven't filed" did well on old records, from
  which the phrases came, and found nothing in eight new sessions.
- **The skill and the instruction file stay as they are.** Stronger words there helped Claude Code and did nothing
  in Codex in six sessions, and the skill is full.
- **It asks after a reply of 200 characters, or when the record of the session has 600,000 bytes.** The numbers are
  guesses. The second is for sessions that talk to the person through a tool, as in a thread of a Claude
  project: there the last message is short. A smaller record is looked through for such a reply. The hook reads
  it on the machine and keeps nothing of it. In Codex, whose record has another format, a short session of that
  kind is not asked.
- **The second time only counts what came since the first,** so a short "thanks" after a break brings no question.
- **What was asked is remembered in a file on the machine,** not in the inbox, whose format stays as it is.
- **The advice is the start of the reason,** "Keep: " or "Leave out: ", and no field of its own.

## What the tests showed

Fresh sessions in small made-up projects, with the build of this change and jobs that were not used to find the
wording. A model counted the loose ends that the person was told of, and how many of them the inbox held.

| | Setting off | Setting on |
| --- | --- | --- |
| Claude Code, 9 and 15 sessions | 5 of 47 | 55 of 67 |
| Codex, 6 and 9 sessions | 0 of 11 | 10 of 13 |

- **Filler:** in 6 sessions with nothing worth keeping, 4 of which were asked, none noted anything. An earlier wording had made 10 of 12
  note something; the question now says what does not count, and that nothing is a normal answer.
- **Advice:** "leave out" 8 times and "keep" 28 times, where the earlier wording gave 4 and 87. A second model that
  did not see the advice found none of the "keep" items useless, and none of the "leave out" ones clearly useful.
- **The last message** was never empty in Codex, which it had been before.
- **An agent that was told to change nothing** noted nothing in one session, until the question said that noting
  changes nothing in the project.

- **Replies through a message tool,** with a stand-in for the one of a project's thread, in Claude Code: all 10
  sessions with something to keep were asked, and 34 of 39 loose ends reached the inbox. The session of 24
  December that lost the two ideas would have been asked at its first end of a turn: its record was given to
  the new hook.

- **Asked again:** sessions of two turns, with the note of the first question moved back by five hours. The second
  question came in all 6 of Claude Code and all 4 of Codex, and 21 of 26 and 6 of 7 loose ends of the second turn
  reached the inbox. Moved back by one hour, no question came in 2 sessions, and 1 of 9 did. On the old records it
  would have been 6 questions more than the 29 first ones.

Not tried with this build: real sessions that run for hours, and a real thread of a Claude project. An idea that comes
up within the four hours after a question is not covered. On the old records one of three known losses was of
that kind.
