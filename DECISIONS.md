# Decisions

**Nothing is added here since 2026-12-24.** Newer decisions and build notes are in
[docs/decisions/](docs/decisions/), one file for each, because branches that added to this file
clashed (issue 14). `tq` is the former name of Bycatch. What stands here still holds unless a newer file says otherwise.

Much of it is about the task tracker that was in Bycatch up to v0.6 and [is gone](docs/decisions/2026-12-25-the-old-task-tracker-is-removed.md).

Where tq v1 departs from its spec (`docs/SPEC.md` up to v0.6), where the spec left a choice open, and why each
was made. `docs/DESIGN.md` describes the result in full; this file is the list of choices.
Known limits that remain are kept in `PROBLEMS.md`.
Where an entry from before 2026-12-22 names the README, the text it means is now in
`docs/health.md` (up to v0.8.0), `docs/security.md` and `docs/development.md`.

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
  remains for releasing without a note. A session end after a handoff has nothing left to
  release and adds no "ended without handoff" note.
- **`ask` parks the task and gives the claim back**, and resolves an omitted task id the
  way `note` does (the task the session holds). A question about no task while holding one
  takes `--general`. Parking is not counted toward the retry cap. Asking the same open
  question again returns it and still parks.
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
  commands free of shell scripting. With `--json` it prints the operation's typed result
  and still exits 0, so every command has `--json` as the spec asks. **`tq version`** is
  added.
- **`tq init --join`** is added. `tq init` in a repository whose backlog belongs to other
  repositories on this machine names them, attaches nothing and exits 5; `--join` attaches
  it. A second clone is thus attached in two steps (see "Storage, modes and identity").
- **`--because` and `--reason` are aliases**, and `reopen` and `cancel` also take the text
  as a positional, because a caller with no memory guesses each of these.
- **Free text may start with a dash.** A pre-pass treats only defined `--flags` as flags, so
  a handoff note written as a bullet list is not parsed as options. `-` reads text from
  stdin, and a bare `--` ends the flags.
- **Mistakes that would drop something silently are usage errors**: a value flag directly
  followed by another defined flag, a single-value flag given twice, an empty value for a
  repeatable flag. `--json` is also accepted before the command.
- **The lesson kind is `howto` on the wire**, as the contract spells it; `--lesson how-to`,
  the spec's spelling, is accepted.
- **No `search` and no `import` command.** `add` is the search-before-filing step by
  design, `query` covers ad-hoc reads (including the full-text tables), and import was not
  asked for.

## Exit codes and error classes

0 ok · 1 failure · 2 usage · 3 not found · 4 candidates found, nothing created · 5 refused,
needs confirmation · 6 conflict (the state does not allow it) · 7 `groom --check` with
fixable findings.

- **`groom` exits 0 whenever it ran**; `groom --check` exits 7 when there are findings an
  agent can fix. Findings are the command's result, and a non-zero exit reads as a failed
  tool call in an agent harness (it can cancel sibling calls). The spec's "reports nothing
  and exits 0" holds either way.
- **`claim --next` with nothing to hand out exits 0** and says where the live work is.
- **Where the spec only says "refused", the class follows the cause.** The state does not
  allow it (ask on a closed task, add under a closed parent, a link that closes a loop,
  `--dup-of` a canceled task, done on a canceled task, cancel of a done task): conflict. A
  malformed input or configuration: usage. A person's word is missing, or the repository is
  not attached: refused. A busy store or a passed deadline: unavailable, retryable.
- **`--help --json` prints `{"command","help"}`**, so a caller that always adds `--json`
  still gets one document.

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
  `prime` names no task and renews nothing; the session-start hook renews every claim.
- **Session end releases on every reason**, including Claude Code's `/clear`, because the
  session id changes there and a claim held by an id nobody will use again would sit until
  expiry. A session that comes back with the same id (resume) takes its tasks back, unless
  anything at all happened on the task since.
- **`claim --next` is not repeat-safe, on purpose.** Subagents share their parent's session
  id and each needs its own task. The result lists what else the session holds.
- **`claim --next` does not hand a session back the task it has just given up** (handoff,
  release or failed check); `claim T` still works.
- **Ties in the queue go to the older task, then the lower id.** The spec's "then age" is
  `created_at`; the id settles tasks filed in the same second.

## Completion checks and the retry cap (rules 5 and 6)

- **"Did any of its children" means any session with a claim or done event on a
  descendant**, not only the one that closed it. It is the safer reading of "independent",
  and fresh sessions are cheap. A session that only split a goal into children did none of
  them and may check it.
- **`done` asks the check gate again**, even on a claim taken as a check: a checker that
  has since claimed or closed a descendant would otherwise be logged as independent.
- **A failed check is tied to the claim**: only a session holding a goal on a claim taken
  as its completion check fails it, by reopening a descendant or filing new work under it
  (`add --parent G`, or `update T --parent G`, which counts the same). A session that splits
  a task it holds is not failing a check; its claim on the parent is given back (a parent
  with open children can be neither closed nor handed out) and that is not a bounce.
- **Making a task live again reopens its done ancestors**, so a goal whose child regressed
  gets its completion check again.
- **Bounces are releases, expiries, reopens and failed checks**, as the spec's "reopen or
  release events" and its "released 3 times" transcript say; clean handoffs count.
  **A release or expiry is forgiven when the same session claims the task next**: a person
  who exits each evening and resumes each morning is not three failed attempts.
- **"Holds the task until it is answered" also stops an agent's `done`.** A stuck task is
  not handed out, and an agent may not close it either, since that would take the problem
  out of the digest before a person saw it; a person may close it. A task waiting on an
  ordinary question can still be closed directly, and its question goes quiet with it.
- **A third bounce at session end raises the cap at once**, so the same session cannot
  resume the task afterwards; a person answers first. Delaying the cap until another session
  claims would need its own bounce arithmetic.
- **What the tool does itself (expiries, retry-cap problems) is logged as actor `tq`, kind
  agent.** The contract has two kinds, and the tool is not a person.

## Grooming and merging (rule 7)

- **"Filed by a person" includes tasks an agent filed with `--for`.**
- **A merge moves only what cannot be derived**: the duplicate's title becomes an alias on
  the survivor (so the next paraphrase still matches), a note records it, and tasks that
  waited on the duplicate now wait on the survivor. Tags are not unioned and children are
  not reparented; open children are reported as orphans. Less to move is less to undo.
- **Undo keeps an alias that something else still relies on** (another merge, or a report
  folded in with `--dup-of`, with the same title). Undo of a merge whose survivor was itself
  merged later does not restore the moved links; following the chain was left out.
- **A `blocks` link to a merged-away task is refused**, naming the survivor. A canceled task
  blocks nothing, so the link would release the waiting task before the work is done.
- **`--confirmed Q-n` needs a question a person answered** (not a withdrawn one), about no
  task or about one of the two tasks involved. `--for` and `--confirmed` together are a
  usage error.
- **Grooming reports duplicates only from pairs recorded when `add --new` overrode a strong
  match.** `add` refuses a strong match without a flag, so every such pair passes through
  it; this keeps `groom` and the grooming count in `prime` a cheap indexed read.
- **Findings that wait on a person (stuck tasks, old questions) are listed separately** and
  do not count toward a clean backlog, so an agent told to groom until clean is not pushed
  into answering a person's questions for them. A question is old from 3 days on.
- **"stalled" in the spec's grooming transcript and "STUCK" in its digest are one state**,
  called `stuck` everywhere.

## Questions

- **A question is open while it is unanswered and its task is live.** Closing or canceling
  a task silences its questions without touching them; reopening brings them back. Nothing
  closes a question as a side effect, so undo needs no bookkeeping.
- **"Blocks N" counts every live task that waits on the question's task**, through parent
  and blocks links in any mix.

## Duplicates (rule 8)

- **`--related S` acknowledges S only.** The spec's letter lets any `--related` bypass the
  stop; but an agent linking a follow-up to its current task would then skip a duplicate it
  was never shown. A strong candidate named by no flag still stops the add unless `--new`.
- **With `--dup-of` no check is run**: nothing is created, so there is nothing to stop.
  `--dup-of S` copies the report's title (as an alias) and keywords to S; the rest of the
  report is listed as not applied, with the command that would apply it.
- **Candidates exclude tasks merged away** (their survivor carries their title) and tasks
  the report itself names: its parent and that parent's ancestors, `--blocks`,
  `--blocked-by`. The 30-day window, that day included, applies to siblings and tasks
  sharing a path as well.
- **The stop's hints name a live candidate**, and with several matches the `--related` hint
  carries `--new`, so that rerunning a hint as printed goes through.
- **The lexical ranker trades recall for not stopping different work.** A title repeated
  word for word always stops; shapes that mark different work on the same feature (a bare
  feature name, a differing number, opposite verbs) never do; labels and paths are not
  compared. A wrong stop costs an agent a confused detour, a missed one a groomable pair.
- **The held-out numbers are not a clean single measurement.** Three candidate rankers were
  compared on the held-out set once; the winner was reworked after attacks showed it
  stopping ordinary work with short titles, and the held-out set was run a second time for
  the final numbers: 26.9% recall, no false positives, no wrong stop in the replay.
- **A failing ranker does not file silently.** A `Duplicates` error stops `add` and offers
  `--new`; a `Lessons` error gives a brief without lessons, which costs nothing irreversible.

## Digest

- **The window defaults to the last 24 hours** (`--since`), matching a daily cron; "needs
  you" and "stuck" are current state, not windowed. Each list shows 10 by default.
- **A "YOURS" line is added**: tasks a person filed that are not being handed out because
  they have no done-when. Otherwise a person's one-line filing waits unnoticed.
- **The webhook URL comes from the environment only.** Such URLs are secrets and
  `.tq.toml` is committed.
- **The push sends only to the configured URL**: no redirect is followed, any 2xx counts as
  delivered, it gives up after 10 s, and only the URL's scheme and host are ever printed.
  A webhook's answer to a refusal can repeat the secret part of its address, as an error
  page naming the requested path does. When the address carries credentials or a query
  string, nothing the webhook answers is quoted: a user name, a password or a query value
  can come back in more spellings than a comparison can list. For a path-only address the
  answer is not quoted when it repeats the path or one of its segments, compared without
  regard to case; parts under four characters are ignored.
  A configuration fault (no URL, a 3xx or 4xx) is usage, a passing fault unavailable; the
  digest is printed first either way.
- **The pushed `text` is escaped for Slack** (`&`, `<`, `>`; issue 46), so that a title written
  by another session cannot mention everyone or put a link under another name. Any other
  receiver sees `&lt;` where a title has `<`; one that minds takes `digest`, which is as stored.

## Storage, modes and identity

- **One SQLite file per project**, in its own directory under the user data directory, WAL mode, pure-Go driver
  `modernc.org/sqlite` (real SQLite, FTS5 compiled in). Chosen over a wasm-based driver for
  its stock file locking and start-up time; measured before the design was fixed.
- **The store gathers no planner statistics, and drops any it finds when it opens.**
  Statistics from a one-task store made `add` take seconds, and no hint overrules
  statistics that claim one row per table. Hot statements pin their plans instead.
- **A local backlog is used only from the repositories attached to it**, not from every
  clone that names it as the spec says. The name is committed, so a repository someone else
  wrote could otherwise read and write one of the user's backlogs. A store records its
  repositories (worktrees of one repository are one). Served mode is gated by its token
  instead. It is not a sandbox.
- **A repository inside another one needs a word of its own** (issue 44): it finds the outer
  project file, which is no sign that the owner meant it. A wanted submodule is attached once
  with `tq init --join` in it, which writes no files, since those would be commits in somebody
  else's repository. Repositories below a project file that is in no repository are held to the
  same, because untrusted code is cloned into a folder of projects as easily as into `vendor/`.
- **An attached repository holds a mark, a random id in its git directory** (issue 45), so that
  another one at the same path is refused. The price: whoever deletes a clone and clones it
  again to the same path attaches it once more, with `tq init --join`. The ids are in a file
  beside the record, because an older tq reads every line of the record as a path. An inode or
  a creation time would have needed no file in `.git`, but inodes are used again and a restored
  backup has new ones.
- **`tq init` attaches only the repository that creates a backlog, or one whose store has
  no record.** Where the record already names other repositories, `tq init` names them,
  attaches nothing and exits 5; a person who sees that it is another clone of one of them
  runs `tq init --join`. The name is committed and public, so a repository opened first can
  take it; the everyday refusals tell a stranger's session nothing about the owner's
  repository, so init is where a person sees whose backlog it is before joining.
- **`tq init` names the project `<directory>-<4 hex digits>`** unless `--project` is given,
  so two unrelated repos with the same directory name never share a backlog. No command
  falls back to a default backlog.
- **The project file holds `project` and `claim_ttl` and nothing else**, as a regular file
  of at most 4 KiB. Anything it could name beyond the backlog is a place a foreign
  repository could aim the user's commands; the size bound keeps the TOML reader cheap.
- **`TQ_DATA_DIR` and `HOME` must be absolute paths.** A relative one would give one project
  a store in every directory a command runs in.
- **Identity**: Claude Code's `CLAUDE_CODE_SESSION_ID` and Codex's `CODEX_SESSION_ID` are
  used when present. With no harness detected the caller is a person only if a terminal is
  attached, and the session falls back to an id derived from actor, host and working tree,
  or from the project name when only `TQ_PROJECT` names it.
- **Local mode goes through the same JSON envelope as serve mode** (encode, dispatch,
  decode in one process), so the two modes cannot drift.
- **Stored text is bounded**: one-line fields refuse every control character, U+2028 and
  U+2029 included, and hold 1,000 characters; other text keeps newline and tab and holds
  256 KiB. Every stored text then stays readable through `query`, whose values stop at 1 MiB.
- **`query` accepts exactly one SELECT/WITH/VALUES statement** on a read-only connection
  with attaching disabled. A read-only connection alone does not stop multi-statement SQL
  from attaching the file read-write. It refuses `pragma_database_list`, which returns the
  path of the store file (on a server, the user's data directory), with a usage error;
  other read-only pragmas such as `pragma_table_info` stay available.
- **`query` is bounded, and `tq serve` refuses it unless started with `--allow-query`.**
  Values, results, statement size, columns, arguments and compound terms are capped and six
  functions that ignore the value cap are refused, but a statement written to keep many
  values alive can still take gigabytes, and on a server any token holder could send it.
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
  network in clear text. It also follows no redirect and keeps loopback off proxies.
- **A loopback server answers only to a loopback `Host`**, so a web page cannot drive it; a
  reverse proxy in front of one has to send the `Host` of the address it forwards to.
- **The token budget is counted as characters of the result's text fields divided by 4**,
  in the core, so text, JSON and HTTP output get the same cut. No tokenizer, no model.
- **A test clock** (`TQ_TEST_CLOCK_FILE`) lets the acceptance tests move time for both CLI
  processes and a server process. When the file does not hold a number, the error names
  the file and its size and does not repeat its content. It is a test seam and documented
  as one, as are
  `TQ_TEST_BIN` (a prebuilt binary for the harness) and `TQ_DEBUG` (a panic's stack).

## Output

- **Text from the backlog is printed as data.** One sanitising writer escapes control and
  format characters, invisible characters and invalid UTF-8 in text mode, and
  `--json` escapes the same runes. Variation selectors pass only where they select a
  registered presentation (U+FE0E and U+FE0F behind such a character or in a keycap), so
  they cannot carry hidden text; the zero-width joiner is escaped, which splits joined emoji.
- **Hangul vowels and finals pass only inside a syllable, and the Hangul fillers never**
  (issue 47, 2026-12-24, chosen while building). A row of them is drawn as nothing and could tell
  an agent something that a person does not see. Korean text is unchanged, also in the decomposed
  form that macOS uses for file names. What it costs: the fillers were printed on purpose before,
  for old Korean text and for names that are meant to look blank; so were the combining grapheme
  joiner and two Khmer vowels, which hide a text just as well. They show as `\u3164` and the like.
- **Titles are cut to 80 characters by printed width**, an escape counting for what it
  prints. Session ids longer than 12 characters are shown as their first 8 in text.
- **The candidates error keeps the spec's transcript shape** (`? …`, the matches, one
  `choose: … | … | …` line) instead of `try:` lines; the hints travel in `--json`.

## Speed

- **The 100 ms target holds for `prime`, `ready` and `claim --next`**, and the benchmark
  holds it on half-live and all-live stores, locally and through a server. Every other
  command stays far below it too, except `export`: a full dump of 10,000 tasks is tens of
  megabytes of JSON and takes a few hundred milliseconds.

## Plugin

- **`tq init` writes plain project files** (a skill, hooks in `.claude/settings.json` and
  `.codex/hooks.json`, an `AGENTS.md` block) rather than requiring a plugin install: it is
  the only route that works for everyone who opens the repo with no extra step. The same
  templates also produce an installable Claude Code plugin under `plugin/`; plugin users
  write the project file alone with `--only project`.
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
- **The Codex rule file ends with `host_executable(name="tq", paths=[])`**, so its rules
  apply only to `tq` called by name, not to a file called `tq` that a session wrote into the
  workspace. The list is empty because Codex rejects a rule file whose paths are not
  absolute on the machine reading it, and a committed file cannot know install locations.
- **Each project's store lives in its own directory** (`<data dir>/<project>/tq.db`), so
  that the sandbox grant above can name one project and nothing else.
- **Hook commands are guarded with `command -v tq`** so teammates and cloud sandboxes
  without the binary see no errors.
- **The session-start text is held under 2,000 characters by the command line**, which
  falls back to shorter views of the same state; the core's token budget cannot promise a
  character count. The hook acts only on the `session_id` its harness sends, and gives
  itself less time than the harness timeouts that init writes.
- **`init` does not write through symbolic links it cannot vouch for.** Files it owns are
  never written through a link; the merged files follow a link only to a regular,
  non-executable file of the same type inside the repository and outside version-control
  metadata. A repository from someone else could otherwise aim `AGENTS.md` at a file under
  `.git/` and have init write into it. A security review prompted the rule.
- **`init` refuses user-level places**: the home directory, a harness's user-level
  directory, the top of the file system. Files there are read by every session on the
  machine.
- **`init --remove` prunes what its removal leaves empty.** Nothing records what existed
  before init, so an empty list, object, settings file or directory that stood on init's
  paths beforehand is not given back; a state file would be one more thing init writes.
  `--no-allow` leaves allow entries out and does not take out earlier ones.
- **`init` reports, and does not change, risky settings it finds**: variables a settings
  file sets that decide where `tq` runs or what it reads (named without values), and allow
  rules or sandbox grants wider than its own.
- **The skill says two things beyond the spec's list**: how a task is worked (claim, done
  with outcome and evidence, handoff, expiry, lessons), and that the harness lets a command
  run freely only as a whole command line. Without the first a session sees the state but
  not the loop; the second is a failure an agent cannot infer.

## Health check (`tq health`)

What comes next for it, and how it relates to grooming, is
[issue 22](https://github.com/ostrenkiy/tq/issues/22).

Built from the owner's brief "Backlog health check and report: handoff" (2026-12-13), a
private document. It gives the framing, the
completion criteria, what is out of scope and what needs the owner's word first. Where it
departs from that brief or settles what the brief left open:

- **The store of this tool is read from its file, read-only, not through an operation.**
  Every operation begins by releasing claims that have run out and renewing the caller's
  own, so a check that went through `export` would change what it reads. `health` opens the
  file the way `query` does (`mode=ro`), still only from a repository attached to the
  backlog, and creates no store where there is none. SQLite may leave its two bookkeeping
  files (`-shm`, an empty `-wal`) beside the store, as `query` does; the store file and its
  content are not written. With `TQ_SERVER` set the store is elsewhere and reading it would
  be a network call, so `health` refuses and says so.
- **One detector for every store.** An adapter returns normalized items; the items are
  loaded into an in-memory database of v1's schema and v1's ranker runs on it through
  `rank.Ranker`, unchanged. A finding is a pair the ranker calls strong; `--json` also
  lists the weaker pairs it proposed, which is the loose candidate list the benchmark
  starts from. A different ranker (embeddings) is a different `Options.Ranker`.
- **A dependency that is done is not a broken link.** The brief lists "a parent or
  dependency that points at a missing, closed or canceled item". Backlog.md and Beads keep
  a dependency on its item after the item is done; that is a dependency met, and reporting
  it would make most finished chains of work a finding. A parent that is done while its
  child is open, and anything that points at a missing or canceled item, is reported.
- **An item with an open child is not asked for criteria of its own.** It is done when its
  children are, which is how v1 treats a goal.
- **Vague is fewer than 8 words in body and criteria together.** A title with two concrete
  criteria can be acted on; a title with "It is broken again." cannot. In a Backlog.md task
  the Definition of Done counts as neither body nor criteria: it is the project's standing
  checklist, copied into every task.
- **Ages come from the store's own dates and are counted in whole UTC days.** Backlog.md
  dates are often a day without a time. An item without any date is not checked for
  untouched or stalled; when no open item has a date, both kinds are left out of the score
  rather than counted as clean, and the output says so.
- **Priority pile-up is one finding for the backlog**: more than a third of at least 10
  prioritized open items at the top priority. The items over the third are what it costs.
- **Score: linear loss up to a cap per kind** (README, "The score"). Weights that sum to
  100 with a plain rate would leave almost every real backlog above 90; the cap says at
  which rate a kind has cost all it can.
- **The top findings take one from each kind in turn**, kinds in order of points lost, so
  five findings are not five of the same kind.
- **One store per run.** Two stores in one directory are a usage error that names both;
  `--store` picks. Nothing is guessed.
- **`health` is not among the commands `init` pre-allows for a harness.** It takes a
  directory; what a session may read outside its repository is a person's call.
- **Backlog.md frontmatter is read by a small reader of its own**, not a YAML library:
  old task files hold lines that are not YAML (`assignee: @name`), the files come from
  repositories nobody here wrote, and no dependency is added.
- **Status words first, then the board.** A Backlog.md status is read as done when it is
  the last column of the configured board (the tool's own rule), then by known words
  ("Won't Do" is canceled), then by its place between the first and last column. A task in
  `completed/` is done and one in `archive/tasks/` is canceled whatever its status line
  says; a draft resolves as a link target and is otherwise left alone.
- **Beads is read from `.beads/issues.jsonl`, not through `bd`.** A clone has no database,
  and the command that makes one writes into the clone and may use the network; the file
  is what a clone holds, for `bd` and for `br`. Wisps, templates, pinned issues and the
  machinery's own records (agents, roles, messages, gates, molecules) are not backlog work
  and are left out. A line that is not an issue is listed as skipped by its number.
- **Beads statuses:** `open` is open and `in_progress` (and `hooked`, on an agent's hook)
  under way; `blocked`, `deferred` and a project's own statuses are open, as in
  Backlog.md: nobody is working on them; `closed` is done; a deleted issue (`tombstone`)
  is read as canceled, so a link to it reads as dropped, not missing; a `br` draft is
  shelved. Priority 0 to 4 reads as 1 to 5; only `blocks` edges are dependencies, and a
  `parent-child` edge (or a hierarchical id, `bd-a3f8.1`) names the parent.
- **The corpus runner is a program of its own** (`corpus/run`), not a command: it starts
  git and uses the network, which nothing in the binary does. It counts ages to the day of
  each repository's last commit, so a backlog is judged as it stood when someone last
  worked there, and checks out only the backlog folders of a shallow clone.

## Duplicate benchmark

- **The pairs and their labels stay on the build machine** (`corpus/local/bench`, ignored by
  git): they are other people's backlog text. The tools that make them (`corpus/bench`) and
  the numbers measured on them are what is committed.
- **Every pair the check reports is labeled, not a sample of them.** The first run's
  reported pairs were few (108 over 42 repositories) and most came from one series of
  templated tasks, so a capped sample would have misstated the share that is wrong.
- **The rest of the pool is sampled by where a pair came from**: the ranker's weaker
  candidates in three score bands, children of one parent, title trigrams, weighted body
  words, and random pairs, each spread over the repositories with a seed. Embeddings were
  not a source: no endpoint was available. Recall measured on such a pool is recall among
  the duplicates some method could find, not among all that exist; the random pairs bound
  what every method missed.
- **Three labels, not two**: same, overlap, different. Many reported pairs are neither the
  same work nor unrelated (one task contains part of the other). Precision is stated both
  ways, with overlap counted as wrong and as right.
- **Labels are proposed by two labelers working apart** (Opus subagents, blind to the
  source of a pair and to the ranker's score, the pairs in different order and the two
  items swapped), and a third reader settles the pairs they split on. Every label is
  marked unconfirmed until the owner has confirmed a part.
- **102 repositories, not 10**, for the pool: the 12 of the first run were picked from the
  top of the ranking and two of them held nearly all reported pairs, so 30 and then 60
  more were drawn at random from the other qualifying ones. 1,480 pairs are labeled.

## Detector health-2: tuning and freeze

- **The benchmark is split by repository, not by pair.** The tuning side is the 12
  repositories of the first run (picked from the top of the ranking and looked at while
  the check was built); the held-out side is repositories drawn at random and never used
  to choose a rule. A split by pair would put tasks of one templated series on both sides
  and make any rule about series look better than it is. The sides are therefore not
  halves by count: 931 labeled pairs tune, the random repositories hold out.
- **One rule was added: a duplicate is a pair, not a family.** A strong pair is reported
  only when neither item is strongly alike to a third open item. On the tuning side v1's
  strong line alone reported 97 pairs, of which 5 were the same work and 6 overlapped; with
  the rule it reports 30, with the same 5 and 6. What it removes are tasks cut from one
  template, which are alike to many siblings each. The pairs left out stay in `--json`,
  marked `series`, and the output says how many there are.
- **The strong line stays where v1 has it.** Reporting from a score of 0.30 with the same
  rule found 8 of the 13 duplicates of the tuning side instead of 5 and reported 143 pairs
  instead of 30, more than nine in ten of them different work. Asking that the bodies be
  alike as well left 10 reported pairs with 3 duplicates among them and lost 2 of the 5;
  with 13 duplicates to tune on, that difference is noise, and a threshold fitted to it
  would not be a finding. Neither is in health-2.
- **No embeddings comparison.** No endpoint was available on the build machine. The ranker
  is still an argument (`health.Options.Ranker`); the comparison is a second run of
  `corpus/bench` once an endpoint is named.
- **"Parent is done" stays a broken link, said in full**: "parent X is done and this is
  still open". It was 67 of 70 broken-link findings in the first run: not a dangling
  reference, but work that the closed parent no longer accounts for.
- **health-2 was committed before the held-out side was measured**, and nothing in it was
  changed afterwards. The held-out pairs' titles had been read once, when the labelers'
  disagreements were settled; no detector output was compared with them before the freeze.

## The first report run

- **The held-out side was enlarged before it was measured**: 60 more repositories drawn at
  random joined the 30, labeled by the same protocol, because 30 random repositories held
  17 duplicates in 2 of them. The 90 are also the Backlog.md sample of the report: random,
  never tuned on, and with every reported pair already labeled.
- **Held-out result for health-2**: 13 pairs reported in 90 repositories, 4 the same work
  (31%, 95% interval 13% to 58%), 7 the same or overlapping; 4 of 18 known duplicates found
  (22%, 9% to 45%). v1's strong line alone: 21 reported, 5 the same, 5 of 18 found. These
  are the numbers after the label review below; before it they read 5 of 13 and 5 of 19. The
  pair rule helps where templated series exist, which is in large backlogs; on a random
  backlog it changes little, and it lost one duplicate whose two copies were each alike
  to a third task. It was not changed after the measurement.
- **The report's sample is 140 repositories, not 50**: 90 Backlog.md and 50 Beads. Beads
  repositories are drawn one per owner, because five owners hold 25 to 56 of them each.
  Rates are over the 78 backlogs with at least 20 items and 10 open ones; the brief's
  bar of 20 items alone would average in backlogs with two open items.
- **For Beads only the reported pairs were labeled**, by two labelers: precision is
  measured there (6 of 18 the same work), recall is not.
- **Reading mistakes found by the runs were fixed after the freeze, the duplicate rule was
  not touched.** Round one (12 repositories): parked board columns read as in progress;
  archived finished tasks read as canceled. Round two (60 more): "Epic: Done" not read as
  done; acceptance sections under other headings or written as prose. Round three (50
  Beads): criteria written inside a description. The final run read all 140 repositories
  without an error.
- **Acceptance sections are read the same way in every store** (`health.Sections`): in a
  Backlog.md task body and in a Beads description, design or notes.
- **The labels that decide the numbers were reviewed blind by a stronger model.** At the
  owner's word on 2026-12-15 one Fable reader labeled 159 pairs without seeing the
  proposed labels: all 103 proposed as same or overlap, all 31 reported pairs proposed as
  different, and 25 unreported pairs that one labeler had seen. It agreed on 130. Each of
  the 29 differences was read and settled (`adjudicated.jsonl`, "review of 2026-12-15"):
  17 pairs called overlap are different work (consecutive steps, different targets), 7
  called same are overlap (one task contains the other and more), 3 called overlap are
  the same work; 2 stay as proposed. The detector was not touched. On the tuning side the
  pair rule still keeps every real duplicate among the reported pairs (5 of 97 before,
  5 of 30 after).
- **Labels by models stand, at the owner's word.** The brief asked that the owner confirm
  a part of the labels. On 2026-12-15 the owner said that labeling by models is acceptable
  and can be automated this way. The report states at its top and in its limits that no
  person checked individual pairs. Nothing was published; where to publish is undecided.

## Detector health-3: overlap and same-title repeats

Two things the first report run left open (backlog task T-19), settled on the tuning side.

- **Overlap stays inside likely duplicates; it is not a finding of its own.** A pair
  labeled overlap is one task that contains part of another. Nothing the check reads
  tells it from the same work: of the 30 pairs reported on the tuning side 5 are the same
  work and 5 overlap, and leaving out the two with equal titles, the same work scores
  0.55 to 0.66 with the ranker and overlap 0.50 to 0.80, with titles and bodies alike to
  the same degree. A finding of its own would be a name the tool cannot assign, with an
  error rate fitted to five pairs. For the reader the first step is the same in both
  cases, to read the two side by side, and the fix now names both ends: "close one as a
  duplicate, or link them if they overlap". The seven kinds and the score stay as they
  are. What changes is how the numbers are told: the report and the README give the
  share that is the same work, the share that overlaps and the share that is different
  work, and no longer call overlap half right.
- **One title on exactly two open items is a pair, whatever else the two are alike to.**
  The pair rule of health-2 withheld a strong pair when either item was strongly alike
  to a third; it withheld with it a task filed twice under one title whose two copies
  both resembled a third task. The same title twice is the plainest duplicate there is,
  and a linter that stays silent about it is wrong in the way a reader notices first. A
  title on three or more open items is a family again and is withheld as before: tasks
  named "Clean up" or cut from a template without a name in it. Titles are compared by
  the check itself (letters and digits, lower case), not through the ranker's reasons, so
  the rule holds for any ranker.
- **What the tuning side says about that rule: it costs nothing there, and shows no gain.**
  The 12 tuning repositories hold two pairs of open items with equal titles; both are the
  same work and both were reported already. health-3 reports the same 30 pairs there as
  health-2 (5 the same work, 5 overlapping, 20 different).
- **The rule was prompted by a miss seen on the held-out side.** That is a departure from
  "chosen on the tuning side only", made knowingly: the pair it was written for is on the
  held-out side, so recovering it there is no evidence. What the held-out measurement
  can still show is what else the rule lets through, and the Beads sample, where no
  rule was ever chosen, shows the same.
- **health-3 was committed before either was measured with it** (commit `acf9788`).
- **Held-out result for health-3**: 14 pairs reported in 90 repositories: 5 the same work
  (36%, 95% interval 16% to 61%), 3 overlapping, 6 different; 5 of 18 known duplicates
  found (28%, 12% to 51%). Against health-2 that is one pair more, the one the rule was
  written for, and nothing else: every reported pair had a label already. The pair rule
  now withholds 7 strong pairs there, 4 different and 3 overlapping, and no duplicate.
  Beads, 50 repositories: the same 18 reported pairs as before (6 the same work, 5
  overlapping, 7 different). Over the three sets 7 reported pairs have equal titles, and
  6 of them are the same work.
- **The report run was redone with health-3** and `corpus/report/aggregate.json`, the
  draft and the README carry its numbers: 32 pairs reported over the 140 repositories, 11
  the same work, 8 overlapping, 13 different. The numbers under "The first report run"
  above are those of health-2 and stay as the record of that version.
- **The embeddings comparison cannot change this version.** The brief rules out
  embeddings as the default, so the comparison (backlog task T-18) adds a second row to
  the report's table and leaves health-3 and its run as they are.

## The embeddings comparison

The brief asks for the lexical ranker to be compared with an embeddings one if an endpoint
is available (backlog task T-18). Chosen on the tuning side, frozen, then measured.

- **A local model, at the owner's word of 2026-12-15: `nomic-embed-text` through Ollama.**
  Ollama 0.40.21 from Homebrew, serving on localhost; the model has 137 million
  parameters, vectors of 768 numbers, the Apache 2.0 license and 274 MB on disk. No task
  text leaves the machine. `embeddinggemma` was pulled first and removed: this build of
  Ollama could not load it, and it comes under terms of use the owner had not seen. One
  model was tried, so this compares the lexical ranker with this small model, not with
  embeddings as such.
- **The ranker is `corpus/embed`, outside the check.** `go run ./corpus/run -ranker embed`
  uses it; `tq health` cannot, and still makes no network call. It is a `rank.Ranker`: it
  embeds every open item once (vectors are cached under `corpus/local/embed-cache`) and
  calls two items strongly alike from a cosine line. The rules of health-3 apply on top,
  the pair rule and the same-title rule. A run made with it names itself, for example
  `health-3+nomic-embed-text(title)@0.94`.
- **The title alone is embedded.** With the first 800 characters of the description added,
  the check found fewer of the 10 known duplicates of the tuning side at every line from
  0.86 to 0.94 (3 at most, against 4 or 5).
- **The strong line is 0.94: where it reports as many pairs on the tuning side as the
  lexical ranker does** (27 against 30), so that the two are compared at the same amount
  of noise. No line does better. What the check reports with this ranker on the 12
  tuning repositories, by line:

  | Line | Strongly alike | Reported | Same work | Overlap | Different | No label yet | Known duplicates found |
  | --- | --- | --- | --- | --- | --- | --- | --- |
  | 0.84 | 4,251 | 181 | 2 | 3 | 31 | 145 | 2 of 10 |
  | 0.88 | 3,155 | 90 | 5 | 1 | 28 | 56 | 5 of 10 |
  | 0.92 | 2,445 | 44 | 4 | 4 | 23 | 13 | 4 of 10 |
  | 0.94 | 1,490 | 27 | 4 | 3 | 17 | 3 | 4 of 10 |
  | 0.96 | 361 | 14 | 3 | 1 | 10 | 0 | 3 of 10 |
  | lexical, health-3 | 97 | 30 | 5 | 5 | 20 | 0 | 5 of 10 |

- **The model sees the paraphrases, and much else.** 9 of the 10 known
  duplicates of the tuning side score 0.82 or more with it, where the lexical ranker
  calls 5 strong. But 5,642 pairs score that high: the tasks of one backlog are about one
  product and are all alike in meaning to a degree. A lower line takes in more of
  everything and finds no more duplicates (5 again at 0.88, among 90 reported pairs), and
  a line that keeps the rest out leaves duplicates below it:
  the ones this ranker misses on the tuning side at 0.94 score from 0.76 to 0.94, and the
  pair rule withholds none of them.
- **The two rankers find different duplicates.** On the tuning side the lexical one finds
  5, this one 4, both 3, either 6 of 10; of the pairs they report, 6 are the same.
- **Two other ways to use the vectors were looked at on the tuning side and not taken.**
  A margin (a pair is strong when it is ahead of either item's next neighbour by 0.02 to
  0.08) finds at most 6 of 10 and then reports 235 pairs or more. Both rankers together
  (lexical score from 0.30 and cosine from 0.92, then the pair rule) report 26 pairs with
  the same 5 duplicates and 5 overlaps as the lexical 30: four false alarms fewer, which
  on 10 duplicates is no finding.
- **Frozen before the held-out side was run with it** (commit `e3a727a`). The three
  tuning pairs without a label were labeled with the held-out ones.
- **Six pairs that only this ranker reports were labeled**, three on each side, by two
  Opus labelers and one Fable reader working apart (`corpus/local/bench-emb`). They
  agreed on five; the sixth, a tuning pair, was settled as the same work with two of the
  three. One held-out pair is a duplicate that no other method had proposed, so the
  known duplicates of the held-out side are 19, not 18, and the lexical ranker's share
  is restated over 19 wherever it is quoted. The pool now holds 1,486 labeled pairs.
- **Held-out result**, 90 repositories, rules of health-3 with each ranker:

  | Ranker | Reported | Same work | Overlap | Different | Known duplicates found |
  | --- | --- | --- | --- | --- | --- |
  | lexical | 14 | 5 (36%, 16% to 61%) | 3 | 6 | 5 of 19 (26%, 12% to 49%) |
  | `nomic-embed-text`, titles, 0.94 | 19 | 11 (58%, 36% to 77%) | 2 | 6 | 11 of 19 (58%, 36% to 77%) |

  The embeddings ranker finds every duplicate the lexical one finds and six more. Of the
  8 it misses, 7 are below its line and 1 is withheld by the pair rule.
- **The gain is one repository's.** The 19 known duplicates sit in two repositories, 13
  and 6. In the first the lexical ranker finds 4 and the embeddings ranker 10; in the
  second each finds 1. The intervals above treat 19 duplicates as 19 independent cases,
  which they are not.
- **Tuning side, with the three pairs labeled**: lexical 30 reported, 5 the same work, 5
  of 11 known duplicates found; embeddings 27 reported, 5 the same work, 5 of 11 found.
  No gain there. The tuning repositories were picked from the top of the ranking; one
  of them, a backlog of 1,121 open items with long series of templated tasks, holds 1,434
  of the 1,490 pairs the model puts at 0.94 or more, and it is that backlog which forces
  the line so high. The held-out repositories were drawn at random and are ordinary in
  size.
- **What follows for the tool: nothing yet.** The brief keeps embeddings out of the
  default, and one model on one repository's duplicates is a lead. It was tested on
  repositories read afterwards and did not hold: "The second batch", below.

## The second batch

The owner asked whether more repositories would help and, on 2026-12-15, said to go
ahead: every remaining qualifying Backlog.md repository with full labeling, more Beads
owners than the 150 proposed, labeling kept lean and the reviews off the strongest model.
That lifts the brief's limit of 200 analyzed repositories for this batch; 781 have been
analyzed (12 to tune, 90 and 329 Backlog.md, 50 and 300 Beads).

- **The report's sample is 769 repositories, and its title counts the 765 that were
  read.** Backlog.md: all 431 qualifying repositories but the 12 the check was built on.
  Beads: 350 owners at random of 1,397, one repository of each. The lists and seeds are in
  `corpus/README.md`.
- **The first report's medians did not survive.** With 78 rated backlogs the median share
  of untouched items was 24% for Backlog.md and 7% for Beads; with 388 it is 0% and 60%.
  A share that is all or nothing in most backlogs has an unstable median. The draft now
  leads with how many backlogs have any and with the upper quartile, and says so.
- **Two reading mistakes in Beads were fixed, and the version stays health-3**, as with
  the earlier ones: the rules did not change. Steps of a wisp that carry no flag of their
  own are known by their id (`prefix-wisp-hash`); in one backlog more than 2,300 of them
  had read as open tasks with a missing parent. A convoy, the orchestrator's record of
  what it delivers, is left out like the other records of the machinery; in the same
  backlog 22 of them had read as the task they track filed twice. Both were found by
  looking at outliers and at what labelers said about pairs, and all lists were rerun.
- **Not fixed: completion criteria under headings in other languages** (`PROBLEMS.md`).
- **The pool of the second batch is narrower than the first** (`corpus/bench/lean.py`).
  Kept whole: every pair either ranker reports and every pair the lexical ranker calls
  strong. Of the pairs with similar titles or a lexical score from 0.30 to the strong
  line, only those the embeddings model puts at a cosine of 0.80 or more, at most 20 of
  a kind in one repository, the closest first; in the first benchmark that floor kept 16
  of the 17 duplicates those two kinds held and about half of the second kind. Siblings
  and the two weaker bands, which had held no duplicate in 180 labeled pairs, are left
  out; 40 pairs of similar bodies and 60 random ones stay as a bound, and held none.
  527 pairs for 325 repositories, where the first way would have labeled 1,208 and more.
  Recall on this batch is therefore over what a narrower search found.
- **Labels of the second batch: Opus readers only.** One labeler for every pair. A second,
  blind, for every pair called same or overlap, every reported pair called different and
  60 of the rest (Backlog.md: 161 pairs, 91% agreement); for Beads, where the pool is
  reported pairs only and most are one title filed twice, every pair called different or
  overlap and 60 of those called same (130 pairs, 94%; all 54 of those 60 that are still
  reported were confirmed). A third, blind, for the 22 pairs the two split on; two of
  three decide, and no pair split three ways. Five pairs that came up after the convoy
  fix were labeled by the session itself as first labeler and went to the second like
  the rest. The blind review by Fable that changed 27 of 159 labels in the first batch
  was not repeated, at the owner's word to save it; the draft's limits say so.
- **Results, rules of health-3 with each ranker** (the lexical one is the check as it
  ships; the embeddings ranker is frozen at 0.94 on titles, see above):

  | Repositories | Ranker | Reported | Same work | Overlap | Different | Known duplicates found |
  | --- | --- | --- | --- | --- | --- | --- |
  | Backlog.md, 325 | lexical | 29 | 10 (34%, 20% to 53%) | 5 | 14 | 10 of 23 (43%, 26% to 63%) |
  | Backlog.md, 325 | embeddings | 35 | 11 (31%, 19% to 48%) | 0 | 24 | 11 of 23 (48%, 29% to 67%) |
  | Backlog.md, 90 + 325 | lexical | 43 | 15 (35%, 22% to 50%) | 8 | 20 | 15 of 42 (36%, 23% to 51%) |
  | Backlog.md, 90 + 325 | embeddings | 54 | 22 (41%, 29% to 54%) | 2 | 30 | 22 of 42 (52%, 38% to 67%) |
  | Beads, 300 | lexical | 165 | 136 (82%, 76% to 87%) | 6 | 23 | not measured |
  | Beads, 300 | embeddings | 168 | 128 (76%, 69% to 82%) | 1 | 39 | not measured |
  | Beads, 50 + 300 | lexical | 183 | 142 (78%, 71% to 83%) | 11 | 30 | not measured |

  `python3 corpus/bench/report_numbers.py` prints these and every other number of the
  draft.
- **The embeddings lead did not hold.** On the 325 repositories read after both rankers
  were frozen, the embeddings ranker finds 11 of 23 known duplicates and the lexical one
  10 (8 both, 3 and 2 alone), with 24 false alarms against 14; no pair that it alone put
  into the pool is a duplicate. The gain in the first 90 was one repository's. On Beads it
  is slightly worse. Recommendation recorded for the owner's decision: no opt-in
  embeddings ranker on this evidence.
- **The 23 known duplicates of the 325 sit in 15 repositories**, at most 4 in one, where
  the 19 of the first 90 sat in 2. That is what the batch was for.
- **The pair rule has a price that the tuning side did not show.** In the 325 it
  withholds 27 of 56 strong pairs: 21 different work, 2 overlap, 4 real duplicates. The
  strong line alone would find 14 of 23 with one report in four right; with the rule the
  check finds 10 with one in three right. Kept as it is: it was not chosen on these
  repositories and is not changed on them (`PROBLEMS.md`).
- **The same-title rule passes a clean test.** Alone it reports 1 pair in the 325
  Backlog.md repositories and 4 in the 300 Beads ones, all 5 the same work. Of 117
  reported pairs with equal titles over all sets, 116 are the same work.
- **Beads is a different picture from Backlog.md, and from the first 50 Beads
  repositories.** There 6 of 18 reported pairs were the same work; in the 300 it is 136 of
  165, of which 108 are one title filed twice and 69 sit in two backlogs. Without those
  two it is 67 of 96. The report gives the stores apart and never one pooled rate.

## Windows

Windows was added on 2026-12-21. Until then v1 had run on macOS and Linux only, and on
Windows it could not open a store.

- **The data directory is `%USERPROFILE%\.local\share\tq`, not a directory under `AppData`.**
  A program installed as a package (the Claude desktop app is one) has what it and its
  child processes write under `AppData` redirected into a folder of its own, without an
  error. A store there would be one store for the sessions of that app and another for
  sessions in a terminal, and neither would see the other's items. Tested with a probe
  file on the build machine.
- **The home directory on Windows is `USERPROFILE`; `HOME` counts only where there is no
  profile.** PowerShell, cmd and a hook started without a shell have no `HOME`, and a
  Unix-style shell can set one that differs. Taking the profile first gives every session
  one directory. `XDG_DATA_HOME` is not read on Windows for the same reason: where a shell
  profile sets it, the sessions that start without that shell would keep a second store.
- **The store's address is a `file:` URI with an empty authority on every platform.** A
  drive path is written `/C:/...` for it. Without that the drive letter stood where the
  host belongs and SQLite refused every address.
- **Text files are LF in every working tree** (`.gitattributes`). Templates are embedded as
  they are on disk and generated files are compared byte for byte, so a CRLF checkout, which
  Git for Windows makes by default, put a carriage return into hook commands.
- **Permission bits are not asserted on Windows.** It reports 0666 for a file and 0777 for a
  directory whatever was asked for. The directories are made by the same calls and are as
  private as the profile they lie in. Tests compare modes where there are modes.
- **A protected directory is an access-list entry on Windows**, a deny entry for everyone set
  with `icacls`, where the Unix tests take the write bit off. The all-or-nothing tests of
  `init` therefore run on Windows too, and pass.
- **A file where a directory belongs is reported as "not a directory" on Windows as well.**
  The system's own number for it there is the one for a path that cannot be found, and its
  text would send the reader looking for a missing directory.
- **The test harness stops its server with Ctrl+Break on Windows**, sent to a process group
  of the server's own. A Go program receives it as the interrupt that Ctrl+C makes, so the
  clean shutdown is tested there as it is with a signal on Unix.
- **A person is recognised at a console only.** cmd, PowerShell and Windows Terminal are
  consoles. The window Git Bash opens hands a program a pipe, and a person there is taken
  for an agent unless `TQ_ACTOR_KIND` says otherwise.
- **The timing tests take a factor from the environment** (`TQ_TEST_TIMING_FACTOR`, a whole
  number, 1 without it). The 30 ms were set on one laptop, and a median is a statement
  about a machine, not about a system: on the Windows build machine `prime` takes 33 ms
  under Windows and 32 ms under Linux. That machine needs 2, or 3 while other packages'
  tests run beside it, and the shared runners of the workflow get 5. The benchmark that
  holds the spec's 100 ms is not widened.
- **Hard links are counted on Windows** by opening the file, since the system hands the
  count over only for an open file. `init` then keeps hard-linked names together there as
  it does on Unix.
- **A test's throwaway store does not wait for the disk** (`store.Throwaway`: the journal in
  memory, no flush). The ranker's tests and the duplicate eval make hundreds of stores and
  fill them statement by statement, and with SQLite's own settings each statement is
  flushed by itself: microseconds on Linux, milliseconds on Windows. On the first run of the
  workflow the ranker's package passed in under four minutes on Linux and was ended by the
  ten-minute test timeout on Windows. With the setting it takes 146 s on the Windows build
  machine where it took 384 s, and the eval 15 s where it took 60 s. The store that `Open`
  makes is not affected.

## Context health, slice one

The loop was added beside v1 on 2026-12-22, from `docs/slice-one-plan.md`: a session notes
a leftover with `tq add`, the Stop hook asks it once to sort, `tq sort` does each item,
sends it to the home of its kind or drops it, and the next brief lists what is unsorted.
A repository is on the loop while `.tq.rules.toml` is in its root. The plan holds the
choices made before the build; these were made in it. Each is a default.

The three points the plan left open:

- **A person answers a question with `tq sort B --answer TEXT`, and the answer makes the
  item a leftover again.** It keeps its title and reason, carries the answer, has no kind
  any more and is asked about once more. The next session reads it in its brief and sorts
  it as the decision or the fact it has become, does what it says, or drops it. So an
  answer leaves through the same drain as everything else, and the program does not have
  to judge what the answer is. An agent may pass a person's answer on by naming the
  person (`--owner NAME`); without a name the answer is refused from an agent, as v1's
  `answer` refuses it.
- **A question is not unsorted, and the brief never flags it.** The brief counts and
  lists the items that wait for a person apart from the unsorted ones, with their age and
  without the age limit. The Stop hook names a question the session noted once, in words
  of its own: put it to the person in your reply. A session can do nothing else about it,
  which nothing enforced until issue 15 (below).
- **The eight kinds stay for the trial.** They are in the preset and nowhere in the code,
  so cutting one is a deletion in a file. Two things keep the choice cheap for a session:
  an item can be noted without a kind, and `tq sort` lists the kinds with a line each
  whenever an unsorted item has none. A word that is no kind (problem, lesson, status,
  report, 24 in all) is refused with what it becomes. The buffer keeps the kind and the
  outcome of every sorted item, so after the trial the kinds can be counted.

What waits for a person (issue 15, 2026-12-24):

- **A question leaves only with a person's word.** Before, a session could settle one alone:
  close it, file it as a decision under the person's name, record it as placed, or call it
  an idea and drop it. Now an agent is refused each of these, with exit 5 as for an answer
  without a name, and is told how to pass an answer on. A person is not refused, because
  what they do with a question is their word on it.
- **An agent passes that word on in one way, `--answer TEXT --owner NAME`, also when the word
  is "drop it".** The issue suggested that `--done` and `--drop` take `--owner` as well. That
  would keep a name and lose what was said. With one way the words stay with the item until
  it is sorted, and whoever sorts it sees when they are worth keeping: "we dropped it in
  March" is a decision to send home. The price is a second command.
- **A slip is corrected with `--kind` alone, by the session that noted the item, until the
  Stop hook has listed it and for ten minutes at most.** Up to the list it was not told to
  put the question to anyone, and it could as well not have noted it. The issue suggested the
  list as the only limit, and the list does not always come: a session that was killed is
  never asked, and what is noted while a session goes on at the
  hook's word is listed a turn later. So who asks and the clock count too. Ten minutes is a
  guess, one constant in the code: a slip is noticed at once or not at all. `--send` with
  another kind is refused from the start: a correction is a step of its own, and nothing is
  filed on the way.
- **What that leaves open.** In those minutes a session can take its own question back and
  drop it, also one that a person made of its item just then. And an item that is made a
  question by mistake after the list needs a person's word to become something else. That
  mistake costs a question too many and loses nothing. To tell these cases apart the buffer
  would have to record who made an item a question and when, which is a new schema in the
  middle of the trial.
- **The kind stays optional, and a title that ends in "?" gets one hint.** The last character
  is all that is looked at, so no model is needed, and the session decides. The hint names the
  kind of the rules file that waits for a person, whatever it is called there.

The command line:

- **One new command, `sort`, and the root help stays on one screen.** The help was full
  at 24 lines, so its last line went into the usage line: "every command takes --help and
  --json" stayed, "flags go anywhere after the command" and "Start with: tq prime" went.
- **A leftover's id is `B-12`.** T, Q and L are the tracker's; `sort` reads its own ids
  and `internal/api` is not touched.
- **On the loop `add` needs a title and `--why`.** A reason is part of the shape of a kept
  item, and it cannot be supplied later by a session that no longer has the context.
  `--kind` and `--done-when` may be given; the flags that describe a task of the tracker
  are refused, so that nothing is dropped without a word. Off the loop `--kind` is refused.
- **`sort` with no item lists, with an item alone shows it, and `--kind` alone sets the
  kind.** A flag that does not go with the chosen way is an error, not ignored.
- **A send remembers what it was told.** The kind, the owner, the done-when and the doc
  are kept with the item, so a send that failed is repeated with `--send` alone. The
  failure is kept too, and the list shows it.
- **How a failed send ends:** a part of the shape is missing: usage (exit 2); the home
  refused the item: conflict (6); the home could not be reached: unavailable (1), which
  is the class that is safe to retry. The item stays in the buffer in all three.
- **`--placed` is open to every kind but a question.** It records where an agent put an
  item by hand, also one whose kind has an adapter: a fact that was worked into its doc
  as prose is better than an entry appended to it. The owner is still required; a path
  that looks like a file of the repository has to exist. Since issue 19 a done-when is asked
  for where the kind needs one, because an agent now puts whole tasks into a tracker.
- **The date is the day of the sort where the session runs**, in the machine's time
  zone. Every time `tq` prints is UTC and says so; a bare date in a doc says nothing of
  the kind, and for somebody working past midnight east of Greenwich the UTC day is
  yesterday. `--date` overrides it.
- **With `--json` the loop adds one key and changes none.** `prime` and the session hooks
  print the tracker's result with `leftovers` beside its fields.

The rules file:

- **A kind names one of five homes:** `github-issues`, `markdown`, `agent` (the agent
  places it), `buffer` (it waits for a person) and, since issue 19, `undecided`. A Markdown kind with a `path` has a
  file of its own; without one, the item names its doc. `needs = ["done-when"]` is how
  the file says that work states when it is done. `[instead]` lists what is not a kind.
- **The file is read strictly.** An unknown key is an error, as in the project file, and
  a file that cannot be used stops `add`, `sort` and `prime` with the reason: while the
  file is there nothing falls back to the tracker. It is read whole by every command, the
  Stop hook included, so it may be 8 KiB at most; the preset is about 4.
- **The preset chooses no tool** (owner, 2026-12-24, issue 19). This replaces the master doc of
  2026-12-21, by which every kind ships with a default home: tasks went to GitHub Issues, and
  ideas and decisions to `docs/ideas.md` and `docs/decisions.md`. What suits this repository had
  become everybody's rule. Kinds, lifetimes and the shape of an item keep their defaults; homes
  are advised and confirmed. This repository's own `.tq.rules.toml` is as it was.

The buffer:

- **Sorting takes the text away.** What stays of a sorted item is its kind, owner,
  outcome, pointer and times: the home has the content, and no history is kept.
- **An item is sorted once**, and the same sort again says "already" and changes nothing.
- **For a while a copy of the text stays behind** (issue 14, below), which is not history: it goes
  as soon as the home has the item for certain.
- **The buffer's file is held to the attach rule of the store** (`project.Admit`): it is
  a local file of the project, and a clone that only knows the project's name gets
  neither.
- **With `TQ_SERVER` set there was no buffer** until step 3 of the shared inbox (below).

The homes:

- **A Markdown entry is a list item**: a bold first line with the day and the title, the
  reason, the done-when where there is one, the owner. It goes to the end of the file or,
  for `FILE#Heading`, to the end of that section. A file or heading of the kind's own is
  made when it is missing; a doc that an item names has to exist, heading included, so a
  slip in a name makes no stray file. The pointer is `file:line`.
- **Line endings: what is in the file is written back byte for byte**, and the added lines
  end in CRLF where the file has any.
- **Two sessions in one working tree do not lose each other's entry.** A lock file beside
  the target exists while a writer works; one older than 30 seconds is taken over.
- **Nothing is written through a symbolic link or outside the repository root.** No
  directory on the way to the file may be a link, nor the file itself: inside the root a
  link can lead anywhere, a git hook included, and a repository can bring one. The new
  content goes into a new file of a random name, which could not have been put there
  beforehand as a link, and the file never comes out executable. A security review of
  the first commit found that the first version wrote through a link at a name it could
  foresee.
- **An entry goes to a Markdown doc and to nothing else.** The file's name has to end in
  `.md` or `.markdown`, no part of its path may be hidden, and it may not be an
  instruction file (`AGENTS.md`, `CLAUDE.md`, `SKILL.md` and their like). Where a person
  has allowed `sort`, it runs without a prompt, and `--to` takes the name of a file from a
  session: without this rule it would let a session add lines to a script, to a settings
  file or to the files every later session takes its orders from, past whatever the
  harness asks before an edit. A rule still reaches an instruction file the way the
  handoff has it: placed by hand.
- **A new issue comes from `gh`**, at first from `gh issue create` and since issue 36 from
  `gh api`, run in the repository root, with no shell, no prompt and 30 seconds to answer. The owner stands in the body
  and is not an assignee: the name need not be a GitHub login. What `gh` says when it
  fails decides the class; what cannot be told counts as "could not be reached", which
  blames nobody's item. Nothing outside the adapter's own tests can choose the program
  it runs.

An issue's type and its day (issue 29, 2026-12-24):

- **Two keys for a kind that goes to GitHub, `type` and `look_again`, and both are off.**
  The preset shows them as comments: types and fields belong to an account, so what one
  has another may lack. The day is counted from the date of the item, in whole days.
- **An idea of this repository is looked at again after 30 days** (owner, 2026-12-24). The
  rules file here got both keys after the new build was installed and not before: an older
  one refuses a file with a key it does not know. `sort` then fails, and the Stop hook goes
  quiet without a message. So every machine that works here needs the new build first.
- **The field is found by its name, and the name is fixed: `Look again on`.** GraphQL
  gives the field's number to whoever may see the field, so no number of an account stands
  in a file. REST lists the fields of a personal account only for a sign-in with the right
  `read:user`, which `gh` does not ask for by itself. Another name would be one more key,
  for which nobody has asked.
- **Every kind goes the same way** (issue 36, 2026-12-24). At first a kind with neither key still
  went through `gh issue create`, so that nothing changed for those who do not use the keys. Two
  things weigh more now: that command does not work in Claude's cloud sessions, which refuse
  GraphQL, and it asks nothing first, so a lost answer could make a second issue. The price is two
  more calls for each send, about two seconds.
- **Where GraphQL is refused, the same is asked over REST**, and not everywhere, because on a
  computer it takes twice as long and cannot tell the number of a date field that no issue uses.
- **A day whose field cannot be found out stops the send.** The other way would be to make the
  issue without its day, and nobody would look at the idea again.
- **Whatever the repository lacks is refused before anything is made, all of it in one
  message.** A type that is switched off counts as missing. Types and labels are taken in
  any case and go out as the repository spells them.
- **A person without write access is refused as well**, where the issue is to have any of the three. GitHub would make the issue, leave
  out its type, day and label, and not say so. The other way would be to let it, since the
  last line of the text names the kind. Refusing won because a send does what the rules
  file says or says that it does not; if outsiders are to send, this is the line to change.
- **What GitHub leaves out all the same is said**, with the address of the issue. A token
  can have fewer rights than its person, and only the answer shows it. Like a lost answer,
  this is an error that leaves an issue behind. The other way would be to report the issue
  as sent, and nobody would look at an idea without a day again.
- **Sending again after a lost answer looks for the issue first.** Before this, a hint said
  to look, and the next session never saw the hint. The question to GitHub is asked anyway,
  so it brings the 100 newest issues along, open and closed. The one that an earlier send
  made has the title and the reason of the leftover, and it came after the leftover was
  noted; for that an item now carries the time of its note home. So a leftover that is noted
  again later gets an issue of its own, although it says the same; an hour is allowed for
  clocks that differ. If the issue lacks what is asked for now, the send is refused with its
  address. A mark in the text of the issue would find changed ones too, but it would stand
  in every issue for the sake of a rare case.

A copy until an item is safe (issue 14, 2026-12-24):

- **tq keeps the text of a sorted item for up to 14 days, and a lost entry comes back into the
  brief** (owner, 2026-12-24). Until then a sort erased the text at once. An entry in a file was
  lost with a worktree that was deleted before a commit, and tq still said "sent". It was so for
  every kind that goes to a file, and a wrong `--drop` could not be taken back. The buffer still
  keeps no history: it holds things "for hours or days, not months" (master doc).
- **The loop goes by what a home says of itself, not by which home it is.** That is the direction
  the owner gave for homes on the same day (issue 28, and "GitHub Issues is not the default home
  for everybody", issue 17). There are three answers: safe on arrival, safe later, and "cannot
  tell". What cannot tell never brings an item back, because a false return costs trust in the
  brief each time. A new home has to answer, and `hometest` holds it to its answer.

What follows was chosen while building, not by the owner:

- **A text is safe once it stands in a second working tree.** Only a commit carries it there. The
  question "has it reached the main branch?" would need Git's objects or git itself, and tq reads
  Git's files only. The price is a branch made from another unmerged one: if both are thrown away,
  the entry is lost.
- **"Nothing was committed" is read from Git's logs as well as from the branch.** The branch alone
  misleads: whoever sends on `main`, then runs `git switch -c` and commits there, leaves `main`
  where it was, and the entry would have come back although it was committed.
- **What may only be on its way gets `age_limit` to turn up**, 3 days, counted from the first time it
  was missed. A branch is often merged and its worktree deleted before the main checkout is pulled.
- **After 14 days a copy goes also when nobody could tell**, for example when the disk was away all
  that time. The choice that the owner made says that it goes then.
- **`--done` and `--placed` can be undone too**, not only `--drop`: the same slip is as easy there.
- **`buffer.db` goes to version 2 with one new table**, and the first command of the new build does
  that. An older build then refuses the file, so there is no way back to it; the other way, a table
  without a new number, would have let an older build go on erasing at once and not say so. The
  steps are a list in `store.File`, one for each version, and a new file takes them all, so a new
  buffer and an upgraded one cannot differ.
- **A newer file is no longer said to be in the way.** The old message for an unknown version told
  the reader to move the file aside and start empty, which for real data is the wrong advice.
- **The skill no longer says that a task becomes an issue or a decision goes to a file.** The rules
  file decides that. Its room went to a sentence that holds for any home: do what the answer to a
  send says makes the item safe.
- **Two branches that each add an entry to one file still clash.** Since then a folder can be the place
  (`docs/decisions/2026-12-24-how-a-folder-became-a-home.md`).

The brief and the hooks:

- **The leftovers stand above the tracker's block, which is left out while the tracker is
  empty** (owner, 2026-12-23, issue 9; until then it was printed as it was). Empty means
  that every count in it is zero. One task, question or finding from before the switch
  brings the block back, so no work drops out of sight, but without the words that `add`
  files a task, which on the loop it does not. With `--json` nothing is left out: the
  counts are there to be read. A tracker that cannot be read is still said to be so.
- **The header of the leftovers is always there**, also with nothing in the buffer.
- **The leftovers block says itself that its titles are text other people wrote.** The
  tracker's block said it for both, and it is mostly gone now.
- **The hook's leftovers block stays under 1,200 characters**, on top of the 2,000 of the
  tracker's block. Items past the age limit come first and are the last to be cut.
- **`prime` fails when the buffer cannot be read; the session-start hook prints one line**
  and the tracker's block: a brief without leftovers would read as "nothing unsorted".
- **The Stop hook asks when the session has noted at least `ask_after` items it was not
  asked about**, 1 by default. The items are marked as asked in the transaction that
  reads them, so two hooks of one session cannot both ask. It never asks while
  `stop_hook_active` is set, and where no buffer file exists it opens nothing.
- **Its answer is one JSON document on stdout with exit 0**, `decision` and `reason`. The
  reason names the items and the three ways out, and ends by saying that the question
  comes once.
- **`session-end` writes one record** where a buffer exists: the session, the actor, the
  harness's reason, the time and how many of its items the session left.

The skill, the plugin and `init`:

- **"One screen" is 45 lines of 90 columns for the skill's body**, measured by a test. The
  skill names the preset's kinds; a repository that changes its kinds changes the skill.
- **The plugin carries the loop: its skill and three hooks.** Each hook is the program and
  its arguments (`"command": "tq"`, `"args": […]`), with no shell. A missing `tq` is
  therefore no longer silent there. Where a repository has no rules file the plugin's
  hooks do what v1's did, and the Stop hook does nothing.
- **A plain `tq init` puts a new repository on the loop** (owner, 2026-12-24, issue 17);
  `--tracker` gives it the tracker. Until then the loop took `--loop`, so a newcomer met the
  frozen tracker first and `add --kind` and `sort` were refused. The other ways were to refuse
  until the person picks one, which makes the first command fail, and to end with a pointer to
  `--loop`, which leaves the newcomer in the wrong place.
- **What is set up already is not switched.** A project file without a rules file means the
  tracker, a project file written by hand included, and `init` says so in its last lines.
  Chosen while building, not by the owner: `--loop` with `--tracker` is a usage error;
  `--tracker` is refused where the rules file is, because leftovers in the buffer would drop
  out of sight; with `TQ_SERVER` a new repository gets the tracker for as long as the loop
  is off there (`initGetsInbox`, one line to change); and the commands that `init` prints for setting up again carry `--tracker`.
- **tq guesses no home** (owner, 2026-12-24, issue 19). Until somebody picks one, items stay in
  the inbox, and the agent asks at the first sort. The other way was to send tasks to
  `docs/tasks.md` until told otherwise. The owner said it of tasks; that ideas, decisions and
  facts wait in the same way was chosen while building.
- **Other tools are reached through the agent's own connector** (owner, 2026-12-24, issue 19). The
  agent creates the item in Linear, Jira, GitLab, Notion or wherever, and tq records its address.
  So one way covers every tool, tq holds no password, and it cannot check that the item is there.
  The built-in homes stay GitHub Issues and Markdown.
- **A home is judged by its properties** (owner, 2026-12-24, issues 19 and 28), so that a kind can
  live in any home that has what it needs. The definition is in `docs/DESIGN.md`, section 11, and
  `init` advises from it after looking at what the project uses.
- **Chosen while building issue 19, not by the owner:**
  - GitHub Issues is taken for every kind, decisions included, with a line on what it lacks.
  - A connector named in the project's settings is preferred to the host of its repository: it was
    set up for the project's tools, and the host only says where the code is.
  - A send that waits for a choice, or for the agent to place the item, ends with exit 0: nothing
    failed. `--json` tells the two apart (`undecided`, `handoff`).
  - An `init` that only names homes changes the rules file and nothing else, since the setup may
    be for one harness. It never replaces a home; that is done by hand.
  - The end of a turn raises a missing home once in a session. No new column was needed: an open
    item of the same subject that was listed before says that it was raised.
  - **An older tq refuses a rules file with `undecided` in it**, as it does any home it does not
    know. Everybody who works in a new repository needs this version.
- **Every home is one entry in one list** (`internal/homes`, issue 24), so that a tool is added
  quickly once the first users have said what they use (owner, 2026-12-24). Chosen while building:
  - The list holds the adapters too, and core packages read it. So the GitHub adapter no longer
    starts `gh` itself: it is handed a runner (`internal/home/run`), which only the command line
    can make and which runs the declared program alone. The other way, a list of descriptions
    beside a table of adapters, would have been two places to keep in step.
  - The settings of a home are read by the names in its entry. Two messages changed with that, both
    for a file that was refused before too: a kind that is no table is said to be none, where the
    library's words printed Go types. Of a key spelt twice (`PLACE`, `place`) the exact one counts;
    before it was either.
- **The help still lists the tracker's commands.** What becomes of them waits for issue 23.
- **`tq init --loop` writes the rules file** (since issue 17 a plain `init` in a new repository
  does too), and `init` in a repository that has the file
  writes the loop's skill in place of the tracker's and a Stop hook for Claude Code. The
  rules file is never rewritten and `--remove` leaves it: it is the repository's own.
- **The block in `AGENTS.md` follows the rules file too** (issue 5). On the loop it says what
  the loop's skill says, in three short paragraphs between the same markers, so that one
  block takes the other's place. It asks for `tq prime` when no brief is in context: until
  a person has trusted the Codex hooks, nothing else prints one. It says to sort before
  the session stops and not that the harness asks, because in Codex that waits for the trust too. A
  repository that was on the loop already gets the block with its next `tq init`.
- **A test holds this repository's own skill and block to the templates**, as another does
  for the plugin. After a change to a template, run `init` here from a fresh build.
- **The hook entries `init` merges into settings files stay shell one-liners**, the Stop
  entry included. `init` finds its own entries again by their command text, and changing
  the form would mean telling old entries from new in files other tools write too. That
  is left for the step that switches this repository.
- **Codex got no Stop hook at first, and has one since 2026-12-24** (issue 18). It was left out
  because Codex ties its trust in a hook to the exact text. But that trust is given to each hook by
  itself, so a third one costs one review with `/hooks`. About half the people who are to try tq
  first use Codex.
- **Its hooks have a line of their own for Windows**, `commandWindows`. Codex runs hooks in PowerShell
  there, where the line for `sh` does nothing and says nothing, so on Windows no hook of tq's had
  ever worked in Codex. Only a repository on the loop gets the lines; the tracker's file stays as it
  was. An entry that is there already is not rewritten, since that would take away its trust:
  `tq init --remove` and `tq init` renew it.
- **`sort` gets no rule for Codex either.** A rule that says "ask the person" was considered. Codex
  takes the strictest rule that fits, so it would overrule a person who allowed `sort` for
  themselves. Without it Codex asks before the command leaves the sandbox.
- **`sort` is not pre-allowed; a person allows it in settings of their own** (owner,
  2026-12-22). `sort --send` can put an item on GitHub as an issue, which is text leaving
  the machine without a question, and v1 kept `digest` and `export` off the list for that
  reason. The first commit of the loop did pre-allow it, since a session cannot drain the
  buffer at the end of a turn if every sort prompts; a security review of that commit
  named the leak: a session that reads a stranger's text and is talked into it could file
  a secret as an issue with no prompt on the way. So `init` writes no rule for `sort` into
  the repository, for either harness, and says in its last lines how a person lets their
  own sessions sort unasked: `"Bash(tq sort *)"` in `permissions.allow` of their own
  Claude Code settings. A rule of that kind in the repository's shared settings allows
  `sort` for everyone who opens it; `init` leaves it there, since a person wrote it,
  names it in its report, and then does not say that `sort` asks. Sending as a command
  of its own, which alone would ask, is a design for after the trial.

The tests:

- **The scenario tests run a stand-in for `gh`, and check that they do.** Their test binary is also the stand-in:
  before any test runs, a copy of it named `gh` is put first on the PATH that every process
  of a test gets, and the run stops there if a lookup finds another. The stand-in writes down
  every call; a test that sends a task fails unless the stand-in is what ran, and a send that
  no test prepared for fails the whole run. A variable alone would have left it to each new
  test to remember.

This repository on the loop:

- **Its hooks come from `tq init`, not from the plugin.** It already had the two that v1's
  `init` wrote, and with the plugin installed as well every hook would run twice.
- **Its decisions go to the section "Noted in sessions" of this file.** The preset names
  `docs/decisions.md`, which would be a second file of decisions beside this one.
- **Its ideas go to GitHub Issues**, since 2026-12-24 ("Noted in sessions"), with the type
  `Idea` and a day 30 days on; its tasks have the type `Task`. The rest of `.tq.rules.toml`
  is the preset.

What v1 keeps:

- **`tq.db` stays at schema version 1 and no tracker operation changed.** The buffer is
  `buffer.db` beside it, with a schema version of its own. `store.Open` is one call of the
  new `store.OpenFile` with the store's own layout.
- **"Nothing that ships starts a process" now has one exception**, the GitHub adapter. The
  import test names it, checks that only the command line reaches it, and holds the
  buffer, the rules, the loop, the home contract and the Markdown adapter to what the
  core is held to.

One item, one entry (step 1 of `docs/shared-inbox-plan.md`, 2026-12-24). What the owner decided is
the shared inbox; the rest was chosen while building:

- **A send reserves its item first**, in the buffer and not in the home, so it holds for every
  home. Without it, six commands at a time that sent each of four items made 21 entries.
- **A reservation is given for a length of time and not until a time of the caller's.** The
  buffer's own clock decides, which a server needs, since two machines can disagree. It also keeps
  an item that turned up again from being judged by the time of its old sort.
- **It lasts two minutes**, twice what the slowest home may take. That is also how long an item is
  blocked after a send that was killed.
- **The holder is a random text for each send**, because one session can run two at a time.
- **A command that comes too late gets `unavailable`**, the class that is safe to try again, and
  not `conflict`: the send may still fail and leave the item.
- **Every note has a key now**, although nothing sends one twice before there is a server. Notes
  made from here on can be recognised then, and the format of `buffer.db` changes once and not twice.
- **`buffer.db` goes to version 3**: three columns with defaults, no row changed.

The three weights (issue 40, 2026-12-24). The owner decided that trash is dropped and shown, that
small details stay without the weight of larger things, that they go under the larger item, and that
one setting chooses. What follows was chosen while building:

- **A rules file without the setting goes on as before.** Only the preset says `quiet`, so new
  repositories get it and no other changes by an update. This one has no line for it, because a
  different sort would blur the trial (issue 16); after the trial it is one line and an `init`. The
  other way, quiet for everybody at once, would have changed what running repositories do.
- **The skill is worded by the setting**, so `init` now reads the rules file. The plugin has one text
  for all repositories, that of the preset; where another setting holds, the command says so.
- **A detail leaves as `placed`, not as an outcome of its own.** `buffer.db` keeps its format, which the
  shared inbox is changing at the same time. An address with `#details` tells it from an item.
- **No owner, kind or done-when for a detail.** Asking for them would make the small way as long as the
  large one, and the larger item has them.
- **Details of a file stand in a second file**, as the owner's design has it. Two branches that add to
  one such file still clash, as with every file (issue 14).
- **Similar entries are shown by `sort B-n` and not by the send.** A send that showed them would come
  too late or stand in the way. So a session that does not look first does not see them.
- **Titles are compared here and not searched for on GitHub.** Looking at an item sends nothing out.
  Closed issues are not looked through.
- **A lost edit on GitHub is found by the versions of the description.** The other ways were a lock, which
  holds on one machine only, and to read once more after writing, which misses a slower writer. That
  GitHub lists every version with its whole text was read from this repository's issues; writing was
  tried against a stand-in only (`PROBLEMS.md`).
- **One purpose, one place** (owner, 2026-12-24): the agent searches all the project's tools before a new
  entry, and an entry that is part of a larger one names it and is named by it. Chosen while building:
  the search is asked for in the skill and at the end of a turn, and tq does not check that it was
  done. The flag is `--part-of`. The entry goes home first, because the line back needs its address;
  so the line can fail when the entry is there, and the answer then hands it over.

  GitHub lists every version with its whole text was read from this repository's issues, and the
  whole was tried on github.com with issue 73.
- **In Claude's cloud sessions an issue gets no detail from tq.** They refuse GraphQL, and REST does not show
  the versions, so a lost edit would go unseen. The agent adds the line itself there. Similar entries
  are not looked for either, and the answer names GitHub as a place to search.
- **The bound on the preset's size went from 4 to 5 KiB**, of the 8 that a rules file may have.

An item and its change name each other (issue 38, 2026-12-24). The owner leaned to linking a change only
when the work has an item, with a setting. Chosen while building:

- **The key is `changes` under `[links]`**, with `item`, `always` and `off`. As with the weights, only the
  preset switches it on, and this repository waits for the end of the trial.
- **The form is read off the address and not off a setting.** Any tool can be a home, and its address is
  all that tq has of an item there. A server under a name of its own is recognised too, because the
  path is looked at and not the host. A wrong guess costs one line that a tracker does not react to.
- **tq says that the tracker shows the change "by itself; if it does not, add the address".** Linear and Jira do
  it only where somebody has connected them, and tq cannot see that.
- **For Jira the key stands alone and in the title**, as its documentation shows it. It does not say whether a
  key behind another word counts, nor that the description does. For Linear the title is one of the places.
- **That a message to a person names an item by number and title** (owner, 2026-12-15) stands in the
  same place of the skill and comes with the same setting, so this repository's copy stays as it is
  until the trial is over.
- **`always` is said and not checked.** A check needs the source control provider, which can wait.

The inbox on a server (step 2 of `docs/shared-inbox-plan.md`, 2026-12-24), chosen while building:

- **`tq serve` shares the inbox only with `--inbox`** (owner, 2026-12-24). It was built without a
  switch first: whoever ran a server for the tracker would have shared the inboxes of the same data
  directory after an update, without having asked for it.
- **The server takes each call of the buffer contract as it is** and adds no rules. So the suite of
  the contract is also the test of the connection, and the rules of the loop stay in one place.
- **A field that the server does not know is refused**, as the tracker does it. Passed over, a guard
  of a newer client, such as the holder of a reservation, would be lost without a word.
- **What was lost is asked for again only where that is safe**: a note with a key, a reservation, a
  sort. A lost answer to the question at the end of a turn is not repeated; the brief still lists
  the items.

The commands on a shared inbox (step 3, 2026-12-24), chosen while building:

- **A note that cannot be sent is kept and the command succeeds.** The session has lost nothing and
  goes on. Only a server out of reach does that; one that refuses is an error, because waiting would
  not help and nobody would see it.
- **The warning about machines that are thrown away is always printed.** Nothing tells tq reliably
  that it runs in a cloud session.
- **What is waiting belongs to one server's address.** Notes for one server never go to another.
- **A copy is judged only on the machine that sent the item.** Elsewhere the file is missing, and
  every item sent to a file would have come back. If the machine is gone, nobody can tell, and the
  copy goes after its 14 days: an entry lost with a cloud session does not come back by itself.
- **The server never holds which file an entry went to**, only a mark for it. A security review
  found that a holder of a key could otherwise have made another person's tq open any path, on
  Windows also one on a foreign server.
- **An item that an agent puts into its home itself is reserved for that session for 15 minutes**,
  so that two sessions do not make the same ticket. It holds without a server too.
- **`tq init` gives a new repository the inbox with a server too**, and says that the server has to
  share it.

Keys for some projects, and whose key it was (owner, 2026-12-24: both belong in v1). Chosen while
building:

- **One line says it all: `NAME: TOKEN [PROJECT ...]`.** The colon with a blank behind it tells a
  name from a token. Two words without it stay an error, or a passphrase would become a name and a
  short key. A token alone means what it meant before.
- **The server's word stands beside the sender's**, and does not replace it. The sender says which
  agent and session it was, which the server cannot know; the server says whose key it was.
- **Answers are marked too**, because an answer is taken for a person's word. That a person gave it
  still cannot be checked, only whose key it came with.
- **The brief does not show it.** `tq sort ID` does. A name on every line would cost every session
  words, and in most inboxes it would always be the same one.
- **The tracker's events stay as they are.** Only the limit to projects holds there.
- **Keys change with a restart of the server**, as before.
- **`buffer.db` goes to version 4**: two columns with defaults, no row changed.

## What runs on GitHub

Chosen on 2026-12-24 (issue 56). ostrenkiy asked for far less time and cost, since the tests
are mostly run on the machine a change is made on before it is pushed; the split below was
made by the agent that did the work. Until then every pull request and every merge ran the
whole suite on Linux and Windows: about ten minutes and $0.15 a run, $8.80 in four days, of
which Windows was three quarters. GitHub Free includes $12 a month for a private repository.

- **A pull request gets one short run, on Linux, and so does a merge.** Changes are made on Windows and macOS, so
  Linux is the system a local run does not cover. `-short` leaves out the timing tests and
  the long random and concurrent ones. The code and the tests are compiled for Windows and
  macOS there as well, which takes a minute without a build cache and seconds with one.
- **A change to documents only starts no run,** except for the documents that tests read:
  `AGENTS.md`, `LICENSE` and `docs/DESIGN.md`. A test that starts to read another one has to
  add it to the list in `.github/workflows/test.yml`.
- **Merges are tested although their pull requests were.** Leaving them out was the first plan.
  On the same day pull request 42 passed, was merged after another one, and `main` failed: a
  test of the one did not hold with the code of the other. Only the run of the merge showed it.
- **The whole suite runs on Linux, Windows and macOS on Monday mornings and on request**
  (`gh workflow run test.yml --ref BRANCH -f system=all`, or one system's name). Ask for it
  before a release, and for a change to code that is particular to one system. macOS costs
  ten times what Linux does a minute, so it is not part of a pull request.
- **`TestRuleCosts` runs with `-v` only.** It checks nothing and prints numbers that Go shows
  with `-v` alone, and it took more than half of the ranker's test time everywhere.

Standard runners cost nothing in a public repository. When this one becomes public, the
whole suite can run for every pull request again.

## Downloads

For the test with friends (issue 39), while the repository is private. Decided by ostrenkiy on
2026-12-24: the name stays for the test, and tq is to come the way people who write code expect,
so through package managers. Most of the friends use a Mac, and about half of them Codex. The rest
was chosen while building:

- **Homebrew and Scoop come first, a file with an installer second.** The file was to be the only
  way when the owner still meant to send it by hand. It stays for people who use neither, above
  all on Windows, where Scoop has to be installed first and winget is not possible yet. The
  archives are the same for all of them.
- **One download for every Mac.** Nobody has to know which processor a Mac has. `release` joins
  the two builds into a universal program itself, because Apple's `lipo` exists only on a Mac. The
  price is 14 MB where one build is 7.
- **A zip for the Mac, not a `.tar.gz`.** Safari takes the `.gz` off by itself, and the command in
  the guide would then fail.
- **The installer is a script beside the program.** It copies one file to `~/.local/bin`, where
  Claude Code's own installer puts `claude`. On Windows it also adds that folder to the person's
  PATH; on the other systems it prints the line, since that file belongs to the person.
- **It takes the quarantine mark off the copy it installs, and says so.** tq is not signed with
  Apple, and macOS does not start a marked program that is not. Starting the installer by name is
  the person's word for it. Signed and notarized downloads would end the need; that takes the
  owner's own membership in Apple's developer programme.
- **It tries the new program before it replaces the old one**, so that a download that does not
  start leaves a working tq in place.
- **It does not copy the inbox.** The guide says how, because an older tq refuses an inbox that a
  newer one has opened, and a copy made while sessions run might not be whole.
- **For Homebrew a formula, not a cask.** ostrenkiy asked on 2026-12-24 for the way that people
  who write code expect. Homebrew puts the mark of a download only on what a cask brings (its code
  names quarantine under `cask/` and not where formulae are installed), and macOS does not start a
  marked program that Apple does not know. The release tool writes the formula, with the checksums
  of the archives it has just packed. On 2026-12-24 Homebrew 7.0.14 installed it from a tap on a
  Mac: the program carried no mark and started. They are to be downloaded from a public repository
  that holds only them and the entries, `ostrenkiy/homebrew-tap`, once ostrenkiy agrees to it.
- **winget is the way tq is to reach people on Windows; Scoop serves the test with friends until
  then.** Decided by ostrenkiy on 2026-12-24, because winget is what people on Windows expect and
  comes with the system. It takes an entry only through Microsoft's public repository, where each
  version is scanned and a moderator reviews it. The download has to be at the publisher's own
  release location; the source need not be public. So a public repository with nothing but the
  built files would do. The advice of the agent that looked it up is to wait until tq is public:
  an entry can be found by everybody, and during a test every fix would wait for a review.
- **The release tool writes the Scoop entry** beside the formula. Scoop takes it from any
  repository, so one can hold both. On 2026-12-24 a temporary copy of Scoop installed tq from it
  on Windows 11, updated it to a second version and took it out again; the hooks work through the
  small program that Scoop puts on the PATH.
- **The downloads are made on a developer's machine, by one command.** While there are few
  versions, a workflow that builds them would only cost minutes on GitHub.

## Dependencies

`modernc.org/sqlite` (BSD-3-Clause), `github.com/spf13/pflag` (BSD-3-Clause),
`github.com/BurntSushi/toml` (MIT), `golang.org/x/sys` (BSD-3-Clause), and what the driver
links (BSD-3-Clause and MIT). The driver's C runtime links `net` and `os/exec` into the
store; no code of this module in the core uses either. The only non-permissive licence in
the module graph, MPL-2.0 on a test-only dependency of the driver's libc, is not compiled
into the binary. `init` reads TOML with a small reader of its own: the library's cost grows
faster than its input on hostile files, and init reads files from repositories it does not
trust.

## Noted in sessions

- **2026-12-22 · Switch to the loop without the week-long tally of repeated decisions**
  Waiting a week for the tally would hold up the trial.
  Owner: ostrenkiy
- **2026-12-22 · Build an optional auto mode, in which a session sorts and sends without asking the person first?**
  In the hand runs both sessions that were asked to sort left items until a person answered; ostrenkiy suggested a setting on 2026-12-22. It would have to be a person's own setting, off by default and not in the committed .tq.rules.toml: with it a repository from a stranger could have text sent to GitHub under somebody's name.
  Answer: After the trial, about 2027-01-05. Then as proposed: a person's own setting, off by default, never in the committed rules file; the session lists what it sent and dropped.
  Owner: ostrenkiy
- **2026-12-24 · Ideas of this repository go to GitHub Issues, not to a file**
  Decided by ostrenkiy on 2026-12-24, after three ideas had been filed there (issues 23 to 25). Ideas and tasks can then link to each other, and docs/ideas.md had not been started, so nothing has to move. It holds for this repository only: what tq gives a new one is still docs/ideas.md.
  Owner: ostrenkiy
- **2026-12-24 · Issues are sorted by GitHub's type and status, and one label says what those cannot**
  ostrenkiy asked for labels that support the system, and then pointed to GitHub's types and fields. An issue has exactly one type, as an item has one kind, and its status moves by itself when a pull request is linked, so nobody has to keep it right. Labels that said the same by hand are gone again: task and next after an hour, and idea once tq could set the type itself (issue 29). What is left is needs-decision, for what waits for the owner. Blocked is a link. AGENTS.md tells agents how to use this, and the trial's baseline notes what that adds to every session.
  Owner: ostrenkiy
- **2026-12-24 · tq v1 gets a shared inbox on a server that people run themselves**
  Decided by ostrenkiy on 2026-12-24. Cloud sessions have no lasting disk, so what they note is lost, and two computers do not see each other's notes. The server holds only the inbox; sessions still send items home themselves, so it needs no access to code or trackers and ties tq to no provider. The local inbox stays the default. v1 ships later for it, and somebody has to run a small server. Not chosen: a local v1 with the server right after, notes kept on GitHub, and a paid hosted server from the start; a hosted version is not part of v1. This replaces the choice of slice one that the loop is off while TQ_SERVER is set, once it is built. Plan: docs/shared-inbox-plan.md. Issue 36.
  Owner: ostrenkiy
- **2026-12-24 · tq and a server people run themselves are free, for teams too; a server we run may cost money later**
  Decided by ostrenkiy on 2026-12-24. In a cloud session tq keeps nothing without a server, so a paid server would lock those people out, and tq needs users before it needs income. Maybe paid later: a server that we run, and controls that only big companies ask for, such as one record for the whole company. Neither is in v1 or planned, and which controls is open; ostrenkiy wants the ideas tested first. The price is that big companies may run tq for years and pay nothing. Not chosen: a paid licence for teams, which needs a second licence and a check in the code, and to decide after the test with friends. Issue 64.
  Owner: ostrenkiy
- **2026-12-24 · GitHub Issues is not the default home for everybody; tq init sets up the homes with the person**
  Decided by ostrenkiy on 2026-12-24. People keep their work in other tools, such as Linear, and leaning on GitHub Issues would be bad for the product: tq is a flexible layer between the trackers, knowledge bases and other tools a project already uses. This repository keeps GitHub Issues for its own tasks and ideas. That tq also becomes independent of source control providers was raised as a likely direction and is not decided. Still open is how init asks, and what happens when nobody answers (issue 19). Until that is built, the rules file of a new repository still sends tasks to GitHub Issues.
  Owner: ostrenkiy
- **2026-12-24 · The owner judges the trial of tq item by item, not by counts**
  Chosen by ostrenkiy on 2026-12-24, before the result is known. Whether the items mattered shows if tq is useful; how many were noted and sorted only shows that sessions follow the rule. On 5 January 2027 the owner says of each item that counts: "I would have missed this", "I would have known anyway" or "noise". The criteria and what counts are in docs/slice-one-plan.md, "How the trial is judged" (issue 16).
  Owner: ostrenkiy
- **2026-12-24 · No opt-in embeddings ranker for the duplicate check**
  On 325 Backlog.md repositories read after both rankers were frozen, the embeddings one found 11 of 23 known duplicates and the lexical one 10, with 24 false alarms against 14; on 300 Beads repositories it was slightly worse ('The second batch' above). The question had waited since 15 December as Q-6 in the old tracker. ostrenkiy left the choice to Claude on 2026-12-24. Not tried: another model, or both rankers together.
  Owner: ostrenkiy
- **2026-12-24 · Before something is filed, the agent looks for the same purpose, and a topic is gathered on request**
  Decided by ostrenkiy on 2026-12-24, after slice two, the health check and grooming turned out to be one topic in many places. The agent searches the homes under two or three names; a new entry that is part of a larger one names it, and the larger one gets a line back. "Groom this topic" joins scattered places into a main one, after a person's yes. It works with any tool, because the agent uses each tool's own search. A comparison of titles found none of these overlaps. Not chosen: only a search skill, which works when somebody remembers to ask; an index of topics, one more place to keep true; and a better duplicate check. Issues 40 and 43.
  Owner: ostrenkiy
- **2026-12-24 · v1 checks the tasks in the tracker; the checks on documents come after v1**
  Decided by ostrenkiy on 2026-12-24, who accepts that v1 ships later for it. On the loop `tq health` gave 100 out of 100 and `tq groom` printed nothing, because both looked at the old, empty tracker only. In v1 they stop doing that, and tq reports old, vague and repeated tasks in a home it can read, GitHub Issues first, and only when asked. The agent had advised to do only the first half in v1. Documents, instruction files, skills and memory are step 2 of issue 22.
  Owner: ostrenkiy
- **2026-12-24 · v1 also settles the clash of two branches in one file, and lets a task wait for a person's yes**
  Decided by ostrenkiy on 2026-12-24. Of 87 merges in this repository since 20 December 18 had a conflict, and in 10 of those DECISIONS.md was among the files; sessions side by side are how tq is meant to be used. And 12 of 14 tasks that a session was asked to sort stayed in the inbox, because it may not file them without a person. The second is built after the trial, because it changes how sessions sort, so v1 comes after 2027-01-05. Issues 14 and 74.
  Owner: ostrenkiy
- **2026-12-24 · `tq groom` says how to groom, and the skill only leads to it**
  Chosen by Claude on 2026-12-24 while building step 1 of issue 43, after ostrenkiy asked to build grooming and make it work great; not yet confirmed. The issue had said "the procedure in the skill, no new command". The skill is at its limit of one screen and loads whenever a leftover is noted, so the procedure would have cost every session. `tq groom` existed and printed nothing on the loop, which read as "all is in order". An update of tq now also brings a better procedure, without a new `tq init`. Not chosen: a second skill, whose description loads into every session and which has to be installed for each harness. To change it, move the text of internal/cli/groom_guide.go into a skill.
  Owner: ostrenkiy
- **2026-12-24 · An agent hears what an entry has to contain before it makes one, for every tool it reaches itself**
  Chosen by Claude on 2026-12-24 while building issue 82; not yet confirmed by ostrenkiy. In a test with GitHub, Codex made 33 issues without tq's adapter and none named the owner: tq said what belongs in an entry only after `--send`, and Codex made the entries before that. Now `tq sort` and `tq sort ID` name that command first, the answer to it says to look for the title before a failed call is repeated, and again after a minute, because GitHub showed a new issue in its list too late in one run, and `--placed` names again what was said too late. tq still takes the address at its word, because it cannot read a tool it has no adapter for. Not chosen: refusing `--placed` without a `--send` before it, which would stop an entry that a person or an earlier session made.
  Owner: ostrenkiy
