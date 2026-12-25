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
  and not as done. Changed the same day: [an agent may close what is solved](2026-12-25-an-agent-may-close-what-is-solved.md).
- **New columns in the inbox** (version 5): that an item is prepared, who approved it, and the larger item it
  belongs to. The first two could not be read from what was there: a question whose kind changes in the rules
  file must stay a question.
- **Two rules of the inbox guard against older clients**: an item that is made to wait without a word on whether
  it is prepared is not prepared, and a change of what was approved takes the yes back. A server applies them
  for every client.
- **The automatic mode** ("Noted in sessions" in `DECISIONS.md`) is not built. When it is, `ask_first`
  should win over it.
- **This repository uses it for tasks and ideas** since [issue 101](2026-12-25-a-person-is-asked-before-tasks-and-ideas-of-this-repository-are-filed.md).
  The line had to wait for the server and every computer, because an older tq refuses the file.

Tried on 2026-12-25 with a fresh Claude Code session in a made-up project: it prepared two tasks, asked,
and passed "yes to the tests one, no to the float one" on. Codex was not tried.

## Old and new versions on one server

Tried on the same day with this build and `aecbc40`, each as the server and as the client.

- **New server, older client: nothing is lost.** The older one lists a prepared item as waiting for a person and
  refuses to end the waiting. It does not know `--yes`: a yes goes through `--answer`, after which the item is a
  leftover with that answer, to be given its kind and owner again. One gap: the session that noted an item can,
  with an older tq, give it another kind for ten minutes, as it can with a question. That takes one session with
  two versions of tq.
- **Older server, new client: everything works but asking first.** Preparing an item fails with `unknown field
  "prepared"` and the advice to compare the versions, and the item stays unsorted.
- **`ask_first` in the rules file stops an older client**: it refuses the whole file and says which key it does not
  know. So the line comes last, after the server, every computer and the setup script of the cloud sessions.
