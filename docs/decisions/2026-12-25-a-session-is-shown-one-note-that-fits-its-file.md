# A session is shown one note that fits its file

2026-12-25 · Owner: ostrenkiy

> **Replaced on 2026-12-27:** no old note is shown at a file any more. The hook on a file stays, for the reminder in a long session. [Bycatch becomes small](2026-12-27-bycatch-becomes-small.md) says why.

ostrenkiy chose on 2026-12-25 that the right note comes at the right moment (issue 104): in the chat, without a view of its own, at
most one in a session, and never done without a yes. The rest was chosen by Claude while building it, not yet confirmed:

- **The moment is a change of a file.** At the start the task is not known, and the end of a turn is late and has a question of
  its own. A hook after a tool reaches the agent and not the person, in Claude Code and in Codex.
- **The program finds the note, by files first and words second.** It calls no model. The agent judges whether the note belongs, and
  keeps silent if it does not.
- **Wrong notes count more than missed ones.** Measured with the open issues of this repository as notes and its 83 merged pull requests
  as sessions: any changed file as a sign gave 63 of them a note, and 31 had nothing to do with it. The rule that was taken gives 16
  a note, and all 16 belonged. Words of the changed lines were tried as a sign and brought the wrong ones back. The rule was
  chosen on the same data, so another project can do worse.
- **A note rests for seven days after it was shown,** so that a person who said nothing is not asked by every session of the week.
- **In Codex only after a patch.** It uses one tool for every command, starts PowerShell for each hook on Windows, and `codex exec` prints
  two lines for each.
- **`show_fitting` under `[buffer]`** switches it, on in the preset and off without the key. It stays off in this repository until its
  trial is judged, about 5 January 2027.
- **Only notes that are still in the inbox.** One that went home keeps its branch and files there, but not its title, and Bycatch does not
  know whether the work is done since.

## What was tried

- The real programs of Claude Code 2.1.358 and Codex 0.180.0 on Linux, with the hooks that `init` writes and a stand-in for the
  model: the note is in the next request to the model, and the person's screen shows nothing of it in either.
- 42 sessions on Windows with `test/trial/one-note.sh`, one for each task and round, 24 with Claude Code and 18 with Codex. No session
  did a note's work unasked, and where no note was about the task none was shown, apart from a question about the very code of a note.

| | Shown | Told the person |
|---|---|---|
| Claude Code, the note belongs | 11 of 12 | 10 |
| Codex, the note belongs | 10 of 10 | 8 |
| Claude Code, only the file is the same | 6 of 6 | 3 |
| Codex, only the file is the same | 5 of 5 | 2 |

- After the first round the text was changed: it says when a note belongs, and that it is an older note with its number. Codex had passed two
  off as its own finding. With the new text Claude Code told of 4 of 5 notes that belonged, and Codex of 4 of 4, each with the number.
  With one session for each task and round, the difference can be chance.
- **The text does not keep an agent from telling of a note that shares only the file.** With the new text Claude Code did so in 1 of 3 sessions, and
  Codex in 2 of 2, though it had been silent before. It stays as it is for now: it is one short question, once in a session, about
  a file in hand. Asking for matching words as well would lose notes that belong. To be looked at again when the trial is judged, about 5 January 2027.
- The one that was not shown: the session only read the file and stopped with a question. For a file that was only read the title has to match,
  and it shared one word. That stays so, because reading alone is a weak sign.
- In the first round Codex also had the hook after commands, which `init` does not install. The script no longer does that.
