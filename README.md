# tq

tq is an inbox for what coding agents leave behind, and it has to drain. A session ends with
things it noticed and did not finish: follow-ups, decisions, corrections, ideas. tq holds them in
a buffer outside the working tree, asks the session to sort them before it stops, sends each one
worth keeping to the place your project already uses for it, and shows the next session what is
still unsorted. That is the loop. It is a layer between the tools you have and takes the place of
none of them: a file in the repository says where each kind of item goes.

tq is one Go binary and a few SQLite files on your machine. It makes no model calls, and the loop
reaches the network only where a kind goes to GitHub, and then through your own `gh`.

## The loop

1. **Note.** When something turns up that has no home yet, the session runs `tq add` with a
   title and a reason.
2. **Sort.** At the end of a turn a hook asks the session, once, about what it noted. It does
   each item, sends it home, or drops it. An item goes home only with a kind, an owner and a
   reason; tq adds the date.
3. **Brief.** The next session starts with a list of what is still unsorted, and how old it is.

Where each kind goes is yours to say, in `.tq.rules.toml`. tq itself can write an entry in a
Markdown file or a GitHub issue. For any other tool a kind gets `home = "agent"`: the agent puts
the item there, and tq records where. The file starts out like this:

| Kind | Where it goes at first |
| --- | --- |
| task | a GitHub issue; it also needs `--done-when` |
| decision, idea | an entry in `docs/decisions.md` or `docs/ideas.md` |
| fact | an entry in the doc named with `--to` |
| question | stays in the buffer until a person answers |
| rule, procedure, plan | the agent puts it in its place and records where, with `--placed` |

## Install

1. **Once per machine.** You need Go 1.27, and `gh`, signed in, while a kind goes to GitHub, as
   tasks do until you change it. In a checkout of this repository run `make build` and copy
   `bin/tq` to a directory on the PATH that Claude Code starts with. On Windows, where there is no
   `make`, run `go build -o tq.exe ./cmd/tq` and copy `tq.exe`; the hooks need Git Bash there.
2. **Once per repository.** At its top run `tq init`, set in `.tq.rules.toml` where things
   go, and commit. Then start Claude Code there and accept the prompt to trust the folder.
3. **If you want no prompt for each sort**, add `"Bash(tq sort *)"` to `permissions.allow` in
   `.claude/settings.local.json`. `init` leaves that to you, because a sort can put text on GitHub.

To leave the loop, sort what is in the buffer, since nothing shows it afterwards; then delete
`.tq.rules.toml` and run `tq init` again. Codex sessions are not asked to sort yet. A repository
that uses the task tracker keeps it when `tq init` runs again; `tq init --loop` moves it to the loop.

## More

- [docs/tracker.md](docs/tracker.md): the task tracker tq started as, which a new repository
  gets with `tq init --tracker`; also every command, `tq health`, serve mode, security, data,
  uninstall and development.
- [docs/DESIGN.md](docs/DESIGN.md): how tq is built; section 11 is the loop.
- [docs/SPEC.md](docs/SPEC.md) and [docs/slice-one-plan.md](docs/slice-one-plan.md): what the
  tracker and the loop were built from.
- [docs/codex-plugin.md](docs/codex-plugin.md): what a Codex plugin would need.
- [DECISIONS.md](DECISIONS.md): choices and their reasons. [PROBLEMS.md](PROBLEMS.md): what is not
  verified, and known limits.
- [docs/knowledge.md](docs/knowledge.md): where the boards, Claude docs and studies around tq are,
  what each one answers, and which are out of date.

Apache-2.0 ([LICENSE](LICENSE)); compiled-in modules are in [THIRD_PARTY.md](THIRD_PARTY.md).
