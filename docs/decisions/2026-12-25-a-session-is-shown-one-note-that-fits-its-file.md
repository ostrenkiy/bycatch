# A session is shown one note that fits its file

2026-12-25 · Owner: ostrenkiy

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
