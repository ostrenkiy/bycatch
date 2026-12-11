# Problems

What got in the way while building tq, what was assumed in order to keep going, and what is
still unverified. Each entry says what to do about it. Decisions that are not problems are
in `DECISIONS.md`.

## Not verified

**Linux: built, not run.** The binary cross-compiles for linux/amd64 and linux/arm64 without
CGO and the test binaries link, but every test ran on macOS (darwin/arm64) only. No Linux
machine was available and the container runtime on this machine was not running.
Assumption: pure Go plus a pure-Go SQLite behave the same on Linux. The parts most likely to
differ are the terminal check, the default data directory and file locking under
concurrency. To close: run `make check` on a Linux machine or in a container.

**Codex: checked statically, never run.** There is no `codex` on PATH. A copy bundled with
the ChatGPT desktop app (0.173.0-alpha) was used to check the generated rules file
(`codex execpolicy check`) and nothing else; no Codex session was started. What `tq init`
writes for Codex follows the published documentation and the source at 0.175.0 as read on
2026-12-10. Unconfirmed there: whether session hooks fire in `codex exec`; when exactly
SessionEnd fires (the documentation contradicts itself: on close, or after 30 idle
minutes); whether the undocumented variables `CODEX_SESSION_ID` and `CODEX_THREAD_ID` stay.
Assumption: if the session id is missing tq falls back to a per-worktree identity, so
claims still work but two Codex sessions in one worktree look like one. To close: run one
Codex session in a repository after `tq init` and look at `tq query "SELECT * FROM events"`.

**Claude Code: facts taken from documentation.** Hook timing on unusual exits (terminal
closed, `--max-turns` reached) and whether sub-agents get their own session id are not
documented. Assumption: sub-agents share the parent's session, so they share its claims; a
session that dies without its end hook is covered by claim expiry.

## Known limits

**The duplicate check is lexical.** It catches reports that share wording with the stored
task and misses a cause filed against its symptom when the two share few words. The numbers
are in the README. The held-out set was used once to choose among three candidate rankers,
so its number is slightly optimistic for the one that won.

## Solved along the way

**No Go toolchain on the machine.** Installed Go 1.27 with Homebrew after asking.

**Sub-agent worktree isolation was unavailable** because the session started before the
repository existed. Work was split over hand-made git worktrees under `.worktrees/`
(ignored by git) instead. No effect on the product.

**Five findings from automated security review during the build**, all fixed in design and
code: an over-broad pre-approved command rule and sandbox grant; a server address read from
the committed project file; a token sent over plain http; `init` writing through symbolic
links; terminal escape sequences in printed task text. See `DECISIONS.md`.
