# Decisions

Where tq v1 departs from `docs/SPEC.md`, where the spec left a choice open, and why each
was made. `docs/DESIGN.md` describes the result in full; this file is the list of choices.

## Answers to the spec's open questions

| Question | Decision |
| --- | --- |
| Final name | `tq`, held in one constant (`internal/brand`). A test fails if the name appears as a string literal elsewhere. |
| Default claim expiry | 8 hours. See "Claims" below. |
| Webhook target for the digest | A generic JSON POST: `{"project","since","until","text","digest":{…}}` to the URL in `TQ_WEBHOOK_URL`. The `text` field makes it work as-is with Slack-style incoming webhooks. |
| Does serve mode stay in v1? | Yes. It shares the core's single dispatch path, so it cost a transport, not a second implementation. |

## Command surface

- **`claim` prints the whole brief** (the same body as `show`). A session that has just
  claimed needs exactly that text, and it saves a round trip.
- **`note --handoff` gives the claim back.** A handoff means the session has stopped; a
  claim kept after it would lock the task until session end or expiry. `update --release`
  remains for releasing without a note.
- **`ask` parks the task and gives the claim back**, and resolves an omitted task id the
  way `note` does (the task the session holds). A question about no task while holding one
  takes `--general`. Parking is not counted toward the retry cap.
- **`reopen` also undoes a cancel or a merge.** One verb for "make it live again"; the
  result of `cancel` prints the exact undo command. There is no separate `undo`.
- **`answer` from an agent needs `--for PERSON` or `--withdraw`.** Questions exist so that
  a person looks. `--withdraw` lets an agent retire its own moot question; it is refused
  for the problems the retry cap raises.
- **`update --release --for PERSON`** lets an agent free another session's claim on a
  person's say-so, logged like the other `--for` uses. People are otherwise the only ones
  who can free a dead session's claim before it expires.
- **`tq hook session-start|session-end`** is added as the one entry point for harness
  hooks: it reads the hook's JSON from stdin, never fails the session, and keeps hook
  commands free of shell scripting. **`tq version`** is added.
- **`--because` and `--reason` are aliases**, and `reopen` and `cancel` also take the text
  as a positional, because a caller with no memory guesses each of these.
- **Free text may start with a dash.** A pre-pass treats only defined `--flags` as flags, so
  a handoff note written as a bullet list is not parsed as options. `-` reads text from stdin.
- **No `search` and no `import` command.** `add` is the search-before-filing step by
  design, `query` covers ad-hoc reads (including the full-text tables), and import was not
  asked for.

## Exit codes

0 ok · 1 failure · 2 usage · 3 not found · 4 candidates found, nothing created · 5 refused,
needs confirmation · 6 conflict (the state does not allow it) · 7 `groom --check` with
fixable findings.

- **`groom` exits 0 whenever it ran**; `groom --check` exits 7 when there are findings an
  agent can fix. Findings are the command's result, and a non-zero exit reads as a failed
  tool call in an agent harness (it can cancel sibling calls). The spec's "reports nothing
  and exits 0" holds either way.
- **`claim --next` with nothing to hand out exits 0** and says where the live work is.

## Claims (rule 2)

- **Expiry is 8 hours.** The failure that costs most is taking a task from a session that
  is still working: two sessions then do the same work, which is the problem tq exists to
  prevent. Agents can work for hours without touching the backlog, and neither harness
  guarantees its session-end hook (crashes, kills and some session switches skip it), so
  expiry is the only backstop and must not fire on live work. Eight hours covers a long
  unattended run while still freeing a dead session's task within the same day. People can
  free a claim sooner (`update --release`), and `--ttl`, `TQ_CLAIM_TTL` or `claim_ttl`
  change the default.
- **Any command by the holder that names the task renews its claim, reads included**, not
  only writes as the spec says. Prior art that expired live interactive work after minutes
  of silence is the cautionary case; a `show` is proof of life as much as a `note` is.
- **Session end releases on every reason**, including Claude Code's `/clear`, because the
  session id changes there and a claim held by an id nobody will use again would sit until
  expiry. A session that comes back with the same id (resume) takes its tasks back.
- **`claim --next` is not repeat-safe, on purpose.** Subagents share their parent's session
  id and each needs its own task. The result lists what else the session holds.
- **`claim --next` does not hand a session back the task it has just given up** (handoff,
  release or failed check); `claim T` still works.

## Completion checks and the retry cap (rules 5 and 6)

- **"Did any of its children" means any session with a claim or done event on a
  descendant**, not only the one that closed it. It is the safer reading of "independent",
  and fresh sessions are cheap.
- **A failed check is tied to the claim**: only a session holding a goal on a claim taken
  as its completion check fails it, by reopening a descendant or filing new work under it.
  A session that splits a task it holds is not failing a check; its claim on the parent is
  given back (a parent with open children can be neither closed nor handed out) and that
  is not a bounce.
- **Making a task live again reopens its done ancestors**, so a goal whose child regressed
  gets its completion check again.
- **Bounces are releases, expiries, reopens and failed checks**, as the spec's "reopen or
  release events" and its "released 3 times" transcript say; clean handoffs count.
  **A release or expiry is forgiven when the same session claims the task next**: a person
  who exits each evening and resumes each morning is not three failed attempts.

## Grooming and merging (rule 7)

- **"Filed by a person" includes tasks an agent filed with `--for`.**
- **A merge moves only what cannot be derived**: the duplicate's title becomes an alias on
  the survivor (so the next paraphrase still matches), a note records it, and tasks that
  waited on the duplicate now wait on the survivor. Tags are not unioned and children are
  not reparented; open children are reported as orphans. Less to move is less to undo.
- **`--confirmed Q-n` needs a question a person answered** (not a withdrawn one), about no
  task or about one of the two tasks involved.
- **Grooming reports duplicates only from pairs recorded when `add --new` overrode a strong
  match.** `add` refuses a strong match without a flag, so every such pair passes through
  it; this keeps `groom` and the grooming count in `prime` a cheap indexed read.
- **Findings that wait on a person (stuck tasks, old questions) are listed separately** and
  do not count toward a clean backlog, so an agent told to groom until clean is not pushed
  into answering a person's questions for them.
- **"stalled" in the spec's grooming transcript and "STUCK" in its digest are one state**,
  called `stuck` everywhere.

## Questions

- **A question is open while it is unanswered and its task is live.** Closing or canceling
  a task silences its questions without touching them; reopening brings them back. Nothing
  closes a question as a side effect, so undo needs no bookkeeping.

## Duplicates (rule 8)

- **`--related S` acknowledges S only.** The spec's letter lets any `--related` bypass the
  stop; but an agent linking a follow-up to its current task would then skip a duplicate it
  was never shown. A strong candidate named by no flag still stops the add unless `--new`.
- **`--dup-of S` copies the report's title (as an alias) and keywords to S**; the rest of
  the report is listed as not applied, with the command that would apply it.
- **Candidates exclude tasks merged away** (their survivor carries their title) and tasks
  the report itself names as parent or blocker.

## Digest

- **The window defaults to the last 24 hours** (`--since`), matching a daily cron; "needs
  you" and "stuck" are current state, not windowed.
- **A "YOURS" line is added**: tasks a person filed that are not being handed out because
  they have no done-when. Otherwise a person's one-line filing waits unnoticed.
- **The webhook URL comes from the environment only.** Such URLs are secrets and
  `.tq.toml` is committed.

## Storage, modes and identity

- **One SQLite file per project**, in its own directory under the user data directory, WAL mode, pure-Go driver
  `modernc.org/sqlite` (real SQLite, FTS5 compiled in). Chosen over a wasm-based driver for
  its stock file locking and start-up time; measured before the design was fixed.
- **`tq init` names the project `<directory>-<4 hex digits>`** unless `--project` is given,
  so two unrelated repos with the same directory name never share a backlog. No command
  falls back to a default backlog.
- **Identity**: Claude Code's `CLAUDE_CODE_SESSION_ID` and Codex's `CODEX_SESSION_ID` are
  used when present. With no harness detected the caller is a person only if a terminal is
  attached, and the session falls back to an id derived from actor, host and working tree.
- **Local mode goes through the same JSON envelope as serve mode** (encode, dispatch,
  decode in one process), so the two modes cannot drift.
- **`query` accepts exactly one SELECT/WITH/VALUES statement** on a read-only connection
  with attaching disabled. A read-only connection alone does not stop multi-statement SQL
  from attaching the file read-write.
- **Serve mode**: tokens come from `TQ_SERVE_TOKENS` or a file, never from the command
  line; the default bind is loopback; there is no TLS (use a tunnel or a reverse proxy).
- **The server is configured only through the environment** (`TQ_SERVER` with `TQ_TOKEN`).
  The committed project file cannot name a server: a repository the user does not control
  could otherwise point every `tq` command, and the user's bearer token, at its own URL.
  The spec asks the project file to name the project, and a sandbox that needs a server
  needs its token set in the environment anyway. A security review of the first version,
  which read `server` from `.tq.toml`, prompted this.
- **The client refuses to send the token over plain `http://` to a host that is not
  loopback.** `tq serve` has no TLS of its own, so a remote server sits behind a reverse
  proxy (`https://`) or an SSH tunnel to localhost; either way the token never crosses a
  network in clear text.
- **The token budget is counted as characters of the result's text fields divided by 4**,
  in the core, so text, JSON and HTTP output get the same cut. No tokenizer, no model.
- **A test clock** (`TQ_TEST_CLOCK_FILE`) lets the acceptance tests move time for both CLI
  processes and a server process. It is a test seam and documented as one.

## Plugin

- **`tq init` writes plain project files** (a skill, hooks in `.claude/settings.json` and
  `.codex/hooks.json`, an `AGENTS.md` block) rather than requiring a plugin install: it is
  the only route that works for everyone who opens the repo with no extra step. The same
  templates also produce an installable Claude Code plugin under `plugin/`.
- **`init` pre-allows the everyday `tq` commands, and only those.** Without any allow entry
  every `tq` call prompts, and under Codex it fails outright, because the default sandbox
  cannot write outside the workspace, where the spec puts the database. So `init` writes one
  allow rule per command an agent uses routinely (prime, add, claim, show, note, update,
  done, reopen, cancel, ask, answer, ready, groom, query) for both harnesses, and for Claude
  Code's sandbox a write grant for this project's store directory alone. `init`, `serve`,
  `digest` and `export` are left out: they rewrite configuration, open a port, or can send
  the backlog off the machine, and those stay a person's decision. `--no-allow` skips all
  of it. A security review of the first version, which allowed `tq *` and the whole data
  directory, prompted the narrowing.
- **Each project's store lives in its own directory** (`<data dir>/<project>/tq.db`), so
  that the sandbox grant above can name one project and nothing else.
- **Hook commands are guarded with `command -v tq`** so teammates and cloud sandboxes
  without the binary see no errors.
- **`init` does not write through symbolic links it cannot vouch for.** Files it owns are
  never written through a link; the merged files follow a link only to a regular,
  non-executable file of the same type inside the repository and outside version-control
  metadata. A repository from someone else could otherwise aim `AGENTS.md` at a file under
  `.git/` and have init write into it. A security review prompted the rule.

## Dependencies

`modernc.org/sqlite` (BSD-3-Clause), `github.com/spf13/pflag` (BSD-3-Clause),
`github.com/BurntSushi/toml` (MIT), and what the driver links (BSD-3-Clause and MIT). The
only non-permissive licence in the module graph, MPL-2.0 on a test-only dependency of the
driver's libc, is not compiled into the binary.
