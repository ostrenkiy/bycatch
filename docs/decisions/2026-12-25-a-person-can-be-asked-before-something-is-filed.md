# A person can be asked before something is filed

2026-12-25 · Owner: ostrenkiy

Build notes of issue 74. ostrenkiy decided on 2026-12-24 that a task can wait for a person's yes and that
several are approved at once, and then to build it before the trial of tq ends (issue 16) and not after.
The choices below were made by the agent that built it; ostrenkiy has not confirmed them yet. How it
works: [DESIGN.md, "A person's yes"](../DESIGN.md#a-persons-yes).

- **The setting is `ask_first = true` in the table of a kind**, in the committed rules file, so that every
  computer, cloud session and harness follows it. Asking is the careful side, so a stranger's repository
  can do no harm with it.
- **Off unless somebody chooses it.** `tq init` asks at a terminal, and tells an agent to ask. A default of
  "on" would change every project that is set up already.
- **`--send` itself prepares** where a person is asked first. A session that knows only the old command
  cannot file anything by mistake, and nobody has to learn a second one. `--ask` is for a single item.
- **`--yes` and `--no` with `--by NAME`, and not `--owner NAME` as for an answer.** The owner of an item and the
  person who approves it can be two people, and the owner is part of what is approved.
- **An agent names the items; only a person can say `all`.** Between the list that the person saw and the
  yes, another session can prepare something.
- **A change after the yes asks again**, also a small one. What goes out is what the person saw. The price is
  a second question when a home refuses an item and the fix changes it.
- **A no drops the item and keeps who said it.** It comes back with `--undo`, and then waits again.
- **Small details are not asked about.** They are one line under an item that exists. To ask there too,
  `Under` in `internal/loop/details.go` has to look at the setting; an item without a kind would need a rule.
- **A finished task that still waits needs the person's word to leave**, by `--no`. It then reads as dropped
  and not as done.
- **New columns in the inbox** (version 5): that an item is prepared, who approved it, and the larger item it
  belongs to. The first two could not be read from what was there: a question whose kind changes in the rules
  file must stay a question.
- **The automatic mode** ("Noted in sessions" in `DECISIONS.md`) is not built. When it is, `ask_first`
  should win over it.
- **This repository does not use the setting yet**: an older tq refuses the file, and the trial should not
  change under way.

Tried on 2026-12-25 with a fresh Claude Code session in a made-up project: it prepared two tasks, asked,
and passed "yes to the tests one, no to the float one" on. Codex was not tried.
