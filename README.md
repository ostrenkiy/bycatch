# tq

tq is an inbox for what coding agents leave behind, and it has to drain. A session ends with
things it noticed and did not finish: follow-ups, decisions, corrections, ideas. tq holds them in
a buffer outside the working tree, asks the session to sort them before it stops, sends each one
worth keeping to the place your project already uses for it, and shows the next session what is
still unsorted. That is the loop. tq routes leftovers to the tools a project already has and takes
the place of none of them: a file in the repository says where each kind of item goes.

tq is one Go binary and a few SQLite files on your machine. It makes no model calls, and the loop
reaches the network only where a kind goes to GitHub, and then through your own `gh`.

## The loop

1. **Note.** When something turns up that has no home yet, the session runs `tq add` with a
   title and a reason.
2. **Sort.** At the end of a turn a hook asks the session, once, about what it noted. It does
   each item, sends it home, or drops it. An item goes home only with a kind, an owner and a
   reason; tq adds the date. A small detail gets no entry of its own: it becomes one line under
   the larger item it belongs to. What was dropped can be brought back for 14 days.
   When a change settles an item later, tq says how the two name each other, such as `Closes #12`.
   Once in a session, and again when it goes on for hours, the hook also asks what the agent only
   told you: ideas in a reply or on a page. They then wait in tq for your yes or no, with the
   agent's advice.
3. **Brief.** The next session starts with a list of what is still unsorted, and how old it is.

Every item has a kind, and every kind has a **home** that a person chose:

| Kind | What it is | What suits it |
| --- | --- | --- |
| task | work someone should do; it also needs `--done-when` | a tracker, where the work closes it |
| idea | something that might be worth doing | a tracker or a wiki |
| decision, fact | what was chosen and why; how something is | files beside the code, or a wiki |
| question | only a person can settle it | it stays in the buffer until they answer |
| rule, procedure, plan | for every session; for a recurring job; for one change | the instruction file, a skill, the change |

`tq init` looks at what the project uses already (its Git remote, its files of decisions, the
connectors named in its settings), advises a home for each kind with the reason, and asks. Nothing
is chosen silently: until somebody chooses, such items wait in the buffer, and the agent asks at the
first sort. A home is one of these:

- **Any tool your agent can reach**, such as Linear, Jira, GitLab, Notion or Confluence:
  `tq init --tasks "Linear, team Web"`. The agent creates the item with its own connector, and tq
  records the address. tq holds no password and calls no such tool itself.
- **Files in the repository**, which tq writes, one for each entry, so that branches merge without a
  conflict: `tq init --decisions files`.
- **GitHub Issues**, which tq makes through your own `gh`: `tq init --tasks github`.

**If you want to say yes first**, run `tq init --ask-first task,idea`. Your agent then prepares such items and
asks you. You answer in the chat, for one or for all of them, and only what got your yes is filed.

`tq init --home KIND=HOME` chooses for one kind. The choices are lines in `.tq.rules.toml`, where a
person can change them. What makes a home fit is in
[docs/DESIGN.md](docs/DESIGN.md#what-makes-a-home-fit).

## Install

1. **Once per machine.** `brew install ostrenkiy/tap/tq` on macOS and Linux, Scoop on Windows, or a file
   with an installer: [getting started](docs/getting-started.md) has the steps, and what to expect in
   the first session. From a checkout, with Go 1.27: `make build`, then copy `bin/tq` to a directory on
   the PATH that Claude Code or Codex starts with. On Windows, where there is no `make`, run
   `go build -o tq.exe ./cmd/tq`; the hooks need Git Bash there. `gh`, signed in, is needed only if a
   kind is to go to GitHub Issues.
2. **Once per repository.** At its top run `tq init`, choose where things go, and commit. Then start
   Claude Code there and accept the prompt to trust the folder.
3. **If you want no prompt for each sort**, add `"Bash(tq sort *)"` to `permissions.allow` in
   `.claude/settings.local.json`. `init` leaves that to you, because a sort can put
   an item where others read it, such as on GitHub.

To leave the loop, sort what is in the buffer, since nothing shows it afterwards; then delete
`.tq.rules.toml` and run `tq init` again. A repository
that uses the task tracker keeps it when `tq init` runs again; `tq init --loop` moves it to the loop.

## More

- [docs/tracker.md](docs/tracker.md): the task tracker tq started as, which a new repository
  gets with `tq init --tracker`; also every command, `tq health`, serve mode, security, data,
  uninstall and development.
- [docs/shared-inbox.md](docs/shared-inbox.md): one inbox for several computers and Claude's cloud
  sessions, on a server of your own.
- [docs/DESIGN.md](docs/DESIGN.md): how tq is built; section 11 is the loop.
- [docs/SPEC.md](docs/SPEC.md) and [docs/slice-one-plan.md](docs/slice-one-plan.md): what the
  tracker and the loop were built from.
- [docs/codex-plugin.md](docs/codex-plugin.md): what a Codex plugin would need.
- [docs/decisions/](docs/decisions/) and, up to 24 December 2026, [DECISIONS.md](DECISIONS.md): choices and their reasons. [PROBLEMS.md](PROBLEMS.md): what is not
  verified, and known limits.
- [docs/knowledge.md](docs/knowledge.md): where the boards, Claude docs and studies around tq are,
  what each one answers, and which are out of date.

tq is free, and so is a server you run yourself, for teams too. A server that we run for you may
cost money one day; there is none today.

Apache-2.0 ([LICENSE](LICENSE)); compiled-in modules are in [THIRD_PARTY.md](THIRD_PARTY.md).
