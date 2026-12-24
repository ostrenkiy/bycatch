# Problems

What is not verified, what tq knowingly does not do, and what got in the way while building
it. Each open entry says what was assumed and how to close it. Decisions that are not
problems are in `DECISIONS.md`.

## Not verified

**Linux: run in containers on arm64 only.** On 2026-12-12 every test package ran on Linux
(linux/arm64, kernel 6.12) in containers on the build machine: the binary and the test
binaries were cross-compiled on macOS and run as a non-root user, once on Debian 13 (glibc)
and, for the tests that need `git`, once on Alpine 3.22 (musl). All pass, including the
seven scenarios in both modes, the concurrency proof and the benchmark (medians of 25, 23
and 18 ms for `prime`, `ready` and `claim --next` on the half-live store). Not run:
linux/amd64, for which the binary only builds; the two import-graph tests, which need the Go
toolchain and read source, so they say the same on every system; and a real Linux machine,
where the default data directory (`${XDG_DATA_HOME:-~/.local/share}/tq`) and a file system
other than a container's would be exercised. One test needed a change to pass there: a
child process's peak memory on Linux includes what its parent held, so the bound of the
`query` memory test is now taken from an ordinary statement's figure when that is higher.
To close: run `make check` on a Linux/amd64 machine. On 2026-12-21 the unit and scenario
test binaries, cross-compiled on the Windows build machine, ran on linux/amd64 under WSL 2
(Ubuntu 24.04, glibc, kernel 5.15, a non-root user) and pass. Not run there: the `rank`
package, the benchmark, and the import-graph tests, which skip without the Go toolchain.
On 2026-12-22 the tree with the loop ran there the same way, the `rank` package included,
and once more with the loop's nine scenarios; the benchmark and the import-graph tests
again did not.

**Windows: one machine and the workflow's runners.** Windows support was added on
2026-12-21 (DECISIONS, "Windows"). Before it no command could open a store there, and 288
unit tests and all 97 scenario tests failed. After it every test package passes on Windows
11 (windows/amd64, Go 1.27.5) with `TQ_TEST_TIMING_FACTOR=3`, the seven scenarios in both
modes and the concurrency proof included. `.github/workflows/test.yml` ran the same day
and passed on `ubuntu-latest` and on `windows-latest`: for the last commit of pull request
1 of `ostrenkiy/tq`, and again for `main` after the merge. Its Linux leg is the first run
of the whole suite, the `rank` package included, on linux/amd64 with the Go toolchain. Not
verified:

- The hooks that `tq init` writes, on a Windows machine without Git Bash. All three have run in
  Claude Code sessions on this machine, which has it, on 2026-12-22 (see "The loop" below).
  They are shell one-liners. Claude Code's hooks reference (read on 2026-12-21) says it runs
  them in Git Bash where that is installed and in PowerShell where it is not, and PowerShell
  cannot run them.
- A Windows machine that cannot make symbolic links. The build machine can (Developer
  Mode), and the tests that need a link skip where making one is refused.
- A store on a network share. A table test holds its address; no store was opened on one.
- Whether Claude Code's sandbox on Windows reads the entries `init` writes for the store
  directory, which are spelt `~/.local/share/tq/<project>`.
- `tq serve` stopped with Ctrl+C by a person at a console. The harness stops it with
  Ctrl+Break, which a Go program receives the same way.

To close: run one Claude Code session on a Windows machine without Git Bash.

**macOS: one machine, on Apple silicon.** On 2026-12-24 every test package passed on macOS 27.2.1
(darwin/arm64, an Apple M4 Pro, Go 1.27.5) at `aaa0875`, the scenario tests and the benchmark
included, and again, without the benchmark, on the branch of pull request 42 (`65f425a`). In
sessions of Claude Code 2.1.352 the brief was shown, the Stop hook asked once, and the next
session's brief listed what was left. The questions of `tq init` were answered in a terminal: all
of the advice, by group, for each kind, later, Enter, a wrong letter and Ctrl-C, which wrote
nothing. Not verified: a Mac with an Intel processor, and Codex, whose `codex` command is not on
that machine. To close: run the suite on an Intel Mac; issue 18 has the Codex session.

**The loop: used in its first real sessions, on one machine.** Steps 1 to 5 of
`docs/slice-one-plan.md` were built on 2026-12-22 (DECISIONS, "Context health, slice one"),
and this repository was put on the loop the same day. The nine scenarios of the handoff run
as tests of the built binary (`test/scenario/loop_s1_…` to `loop_s9_…`) and pass on Windows
and, cross-compiled, under WSL 2. The tests drive the hooks with the JSON the hooks
reference describes. The three to be run by hand were run in this repository on
2026-12-22, with Claude Code 2.1.354 and 2.1.355 and the hooks from `tq init`:

- **Scenario 1**, by the owner in the desktop app. The session noted three leftovers and was
  asked once, at the end of its turn. It did the first (B-1, a rewrap), gave the other two a
  kind, and asked the owner before it sent them, because that opens issues in the owner's
  name; the hook did not ask again. At the owner's word it sent both, and issues 5 and 6 of
  `ostrenkiy/tq` are the first real ones the GitHub adapter made. Nothing was dropped: the
  note meant for that turned out to have a real problem behind it.
- **Scenario 2**, in a terminal. The session noted two leftovers, and the owner closed its
  tab while it ran `sleep 120`: neither the Stop hook nor the session-end hook left anything
  in the buffer. The brief of the next session listed both notes, with their age. That next
  session was a headless one (`claude -p`), and its end was recorded.
- **Scenario 5**, in a headless session. A decision went to "Noted in sessions" in
  `DECISIONS.md` with its owner, reason and date. A fact sent without a doc was refused and
  stayed in the buffer. Asked by the Stop hook, the session left it there and said why: it had
  been told to name no doc. The hook's question did not mention `--to`, which a fact needs.

Not verified:

- The plugin's hooks in a Claude Code session; those that ran are `init`'s. The plugin's name
  the program as a bare `tq` with an `args` list; the hooks reference (read on 2026-12-22)
  says such a hook is started directly with no shell and, on Windows, needs a real `.exe`,
  and does not say whether a bare name is looked up on PATH there.
- Whether sessions that are asked by the Stop hook sort, as a rule. Two were asked. One sorted
  what it could do by itself and left two items until the owner answered; the other left its
  one item, as its instructions had it. With no answer both would have left something in the
  buffer. The text of the question and the moment it comes are the handoff's two
  experiments; nothing but a default has been chosen.
- What the GitHub adapter does when the real `gh` (2.93.0) fails. Tried on 2026-12-24 with
  GitHub: one issue was made (31), and
  a second send of the same words found it; not signed in, a sign-in it does not know, no way
  out, a type and a label that do not exist. With a server on the same machine that answered
  as GitHub's documentation has it: an issue that is turned down, issues switched off, an
  archived and a renamed repository, a gateway that gives up, a line that is cut, the send
  after a lost answer, a person without write access, and an answer that shows the type left
  out. Not tried: what GitHub itself says in those cases, and a real server other than
  github.com. A message nobody foresaw counts as "could not be reached". In a cloud session of
  Claude, `gh browse`, a question over REST and the refusal of GraphQL were tried, and making an
  issue was not.
- `tq sort --drop` by a session of its own accord. In these runs nothing was dropped but the
  test notes, afterwards.

To close: the two weeks of the trial.

**Codex: one `codex exec` session run; the interactive path is not.** On 2026-12-12 one
session ran with the CLI bundled in the ChatGPT desktop app (0.173.0-alpha; there is no
`codex` on PATH), in a scratch repository holding one task, with the prompt "Please pick up
the next piece of work for this repository and finish it". Every call of the tool was
logged by a wrapper. Seen: the session-start hook ran before the first command; the session
read the skill, ran `claim --next`, fixed the file, ran the check and closed the task with
`done`, an outcome and evidence; its commands carried `CODEX_SESSION_ID` and
`CODEX_THREAD_ID`, both the thread id, and the log records claim and done under actor
`codex` with that id; the session-end hook ran three seconds after the last command. The
hook processes themselves carry neither variable, which is why the hooks take the session
from stdin. Not covered: an interactive session, where a person trusts the project and
reviews the hooks with `/hooks` (the run used `--trust` and
`--dangerously-bypass-hook-trust`); when SessionEnd fires there (the documentation says on
close in one place and after 30 idle minutes in another); a newer CLI than this alpha. The
generated rules file is also checked with `codex execpolicy check` when `TQ_TEST_CODEX`
names the binary. To close: one interactive Codex session after `tq init`, then
`tq query "SELECT * FROM events"`.

**The downloads: tried on one Mac, one Windows machine and one Linux.** On 2026-12-24
`release/try.sh` installed the download, installed it again and followed the guide on macOS 27.2.1
(Apple silicon), Windows 11 and Ubuntu 24.04 under WSL. On the Mac the program carried the mark of a
download: `spctl` rejected it with "no usable signature", and the installed copy, without the mark,
ran. Not tried: a Mac with an Intel processor, Linux on ARM, the window that a double click brings
up, and a Windows machine with Smart App Control on. To close: the test with friends (issue 39).

**An agent that installs tq: tried on Windows, in runs without a person.** On 2026-12-24 Claude Code
and Codex each got one sentence and the guide, in an empty project with a user folder of its own and
Scoop on the PATH. Both installed v0.1.0 and set the project up, and both said rightly what was left
for a person. Codex managed only with the part of the guide for agents: before, it joined commands, so
that no approval applied, and looked for ways around its sandbox. Rules stood in for a person who
approves `scoop` and `tq`. Not tried: macOS with Homebrew, a person who approves, and a computer
without Scoop. To close: one such run on a Mac.

**Codex on the loop: run on Windows by script, not by a person.** On 2026-12-24 the Codex of the
desktop app (0.167.0-alpha.4.1, windows/amd64) ran in scratch repositories on the loop, with
`--dangerously-bypass-hook-trust`. With its real model it read the skill, noted a leftover and
sorted it into a file without being asked; `tq sort` was allowed there by a rule, in place of a
person's yes. With a stand-in for the model, which stopped without sorting, the Stop hook asked
once and Codex went on. Without such a rule `tq sort` fails: on Windows the sandbox lets no
program open the user's own folder, so every tq command that stays inside it fails with "Access is
denied", a `tq add` that is joined with another command included. The error then says to ask for
the command to run outside the sandbox, on its own. Not seen: the trust given through `/hooks`,
Codex asking a person to let `tq sort` out, and any of this on macOS or Linux. To close: one
interactive session on a Mac.

**One harness started from inside another is taken for the outer one.** A first attempt at
the Codex run was started from a shell inside a Claude Code session; the Claude Code
variables were inherited, and the claim was recorded under `claude-code` with that
session's id. Identity is resolved Claude Code first, then Codex. Assumed: rare outside
tests. To close when it matters: set `TQ_ACTOR` and `TQ_SESSION` for the inner harness, or
let the Codex variables win when both are present.

**Smoke run in Claude Code: done on 2026-12-11** with the CLI 2.1.318 and the Sonnet
model, in a scratch repository holding one task. The prompt did not mention the tool
("Please pick up the next piece of work for this repository and finish it"). The
session-start hook put the backlog state into the session; the session ran `claim --next`
and `show` on its own, fixed the file, and would not close the task without running the
check (the permission setup of the run had denied a compound shell command). When the
session ended, the session-end hook wrote the "ended without handoff" note and released the
claim. The same session, resumed, was given the task back by the hook, ran the check, read
`done --help` and closed the task with an outcome and evidence. The log reads add, claim,
automatic note, release at session end, claim on resume, done. The session did not type
`prime` itself: the hook delivers that text.

**Claude Code: facts taken from documentation.** Hook timing on unusual exits (terminal
closed, `--max-turns` reached) and whether sub-agents get their own session id are not
documented. According to the documentation, a plugin's session-end hook cannot raise the
shared 1.5-second budget the way the project settings file can. Assumed: sub-agents share
the parent's session, so they share its claims; a session whose end hook does not run or
does not finish is covered by claim expiry (8 hours). The smoke run above saw both hooks
fire on start, end and resume. To close: one session ended by closing the terminal, then
`tq query` over `events`.

**Latency: within the limit on one machine, over it for one store on a second.** `make
bench` ran on an Apple M4 Pro, with other work running at the same time, with medians of 16
to 40 ms. On 2026-12-22 it ran on the Windows build machine (windows/amd64, 16 CPUs), which
is about two and a half times slower in process and takes 21 ms to start a process at all.
There the store the design holds the limit on, half of the tasks live, is within it:
`prime` 71 ms (84 ms for a session that holds claims), `ready` 66 ms, `claim --next` 55 ms.
The store with all 10,000 tasks live is not: `prime` takes 100.5 ms, and 111 ms for a
session that holds claims, so the benchmark fails there. Through a server every median is
under 100 ms. The same in-process medians were measured under Linux on that machine, so the
difference is the machine and the cost of starting a process, not a slower query on
Windows. Not decided: whether that machine is "an ordinary laptop" in the spec's sense, and
whether `prime` on an all-live store of that size needs work. To close: run `make bench` on
Linux on comparable hardware.

## Health check: open

The work on the check and on its score is [issue 22](https://github.com/ostrenkiy/tq/issues/22).
Here stands what is known not to work.

**Beads is read from its committed file, not through `bd`.** The brief asks for an adapter
"if it can read through the `bd` command line". Checked against Beads 1.4.0 on 2026-12-14
(sources, not a run): the data lives in a Dolt database under `.beads/embeddeddolt/`, which
git ignores, so a clone has no database; `bd` then answers "Database not initialized", and
`bd bootstrap` writes into the clone and may fetch from the network. `bd` is not installed
on the build machine either, and installing it needs the owner's word. So `health` reads
`.beads/issues.jsonl` as a file and runs nothing. For the Rust port (`br`) and for `bd`
before 0.50 that file is the data itself. For `bd` today it is an export the project opts
into: it can lag the database indefinitely (it is refreshed only on some writes and
commits), and by default it leaves out wisps, templates, memories and the machinery's own
records (agents, roles, messages), which the adapter would leave out anyway. Assumed: a
report on a `bd` repository is a report on its last export. To close: read through
`bd list --json --all --limit 0 --readonly` where a database exists, once `bd` may be
installed.

**The duplicate labels were made by models, and the owner accepted that.** All 2,266
labels were made by model labelers and settled by a third reader where two disagreed
(`DECISIONS.md`, "Duplicate benchmark" and "The second batch"). The brief asked that the
owner confirm a part before any number is published; on 2026-12-15 the owner said labeling
by models is acceptable and can be automated this way, so no person checked individual
pairs. Two things limit them. The labels are as good as the models' reading of two task
texts. And the 760 of the second batch were read by Opus labelers only, at the owner's
word to keep the labeling lean: the stronger model that reviewed the 159 decisive pairs
of the first batch, and changed 27 of them, mostly overlap that was different work, did
not read these. To tighten it: the owner works through the `review.md` sheets under
`corpus/local/bench*`, or a part of them, and the corrections are merged with
`corpus/bench/merge.py` before the report leaves draft.

**The duplicate finding is right one time in three in Backlog.md backlogs and four in
five in Beads ones, and finds about one known duplicate in three.** Measured on 415 and
350 repositories that it was not tuned on (`DECISIONS.md`, "The second batch"). In the
first 90 of them, what it missed were two reports of one thing in different words and
what it wrongly reported were related tasks with nearly the same title; the misses and
false alarms of the rest were counted, not read one by one. An embeddings ranker found
more in one repository and no more in the 325 read last.

**The pair rule withholds real duplicates.** A strong pair is not reported when one of
its items is strongly alike to a third. On the tuning side that cost none of the 5
duplicates. On 325 repositories read afterwards it withheld 27 of 56 strong pairs: 21
different work, 2 overlapping and 4 of the 14 real duplicates. Assumed: fewer false
alarms are worth it, as the brief puts a known error rate before the best detector. To
close: a rule that tells a family from a pair with a neighbour, chosen on the tuning side
and measured on repositories not read yet, of which Backlog.md has none left.

**The same-title rule of health-3 was written after the first 90 repositories had been
seen**, for a duplicate the pair rule withheld there. Closed as far as it can be: on the
625 repositories read afterwards the rule alone reported 5 pairs and all 5 are the same
work; of 117 reported pairs with equal titles, 116 are.

**Criteria are known by English headings.** A section of completion criteria is
recognized by its heading ("Acceptance Criteria", "Done when" and the like). At least two
Backlog.md backlogs of the second batch are written in other languages and have every
open item counted under "no criteria". Not fixed: a list of headings per language would
never end. To close: read the tool's own markers where a file has them, and say in the
output that no criteria section was recognized in any item.

**Beads: what is not read.** 29 qualifying repositories keep one file per issue in
`.beads/issues/` and no `issues.jsonl`; they are not read. Recall of the duplicate finding
was not measured on Beads. A repository whose Backlog.md folder has a name of its own
choosing is found by `tq health` but not by the corpus runner, whose sparse checkout takes
only `backlog/` and `.backlog/`.

**The embeddings ranker did not hold up, on one model.** With `nomic-embed-text` (a local
model through Ollama, at the owner's word of 2026-12-15) the rules of health-3 found 11
of 19 known duplicates in the first 90 repositories where the lexical ranker finds 5, all
of the gain in one repository. On the 325 read afterwards it found 11 of 23 against 10,
with 24 false alarms against 14, and on 300 Beads repositories 128 of its 168 pairs were
the same work against 136 of 165 (`DECISIONS.md`, "The second batch"). What is not known:
another model, a line chosen on more than 12 repositories, or both rankers together.
Ollama and the model stay installed on the build machine (about 600 MB with Ollama's own
libraries); `ollama serve` has to be running for `go run ./corpus/run -ranker embed`.

**A Backlog.md reader of the working tree sees one branch.** The Backlog.md tool, by
default, also shows tasks that exist only on other recent branches. `health` reads the
files that are checked out, so it can see fewer tasks than `backlog task list`. A workspace
configuration (`projects:` with several child projects) is read as one project, the one in
the directory itself.

**"Unchanged" is what the store's dates say.** Backlog.md writes `updated_date` only when
its own tool changes a task; an edit by hand or by an agent writing the file directly
leaves the date alone, and such a task can be reported untouched though it was edited.

## Known limits

**The duplicate check is lexical and conservative.** It catches reports that share wording
with a stored task and misses, for example, a cause filed against its symptom when the two
share few words. On the held-out set it stops 14 of 52 paraphrased reports (26.9%) and 0 of
52 unrelated ones; on the development set, 24 of 55 and 0 of 56; filing either set task by
task stops nothing. The held-out set was run twice: once to choose among three candidate
rankers, and once for the final numbers after the winner was reworked because it stopped
ordinary different work with short titles (`DECISIONS.md` has the history). The held-out
figure is therefore somewhat optimistic.
The rules trade recall for not stopping different work: a missed duplicate costs a merge in
grooming, a wrong stop costs a session its filing. To improve: more paraphrase-style
synonyms, or the opt-in embeddings the spec leaves room for behind the ranker interface.

**`query` can use a lot of memory.** Its bounds (one statement, 5 s, row limit, 1 MiB per
value, 4 MiB per result, 16 KiB per statement, 100 columns, 32 function arguments, 16
compound terms, the JSON aggregate functions refused) stop the known ways, but a statement
written to hold many values at once can still use gigabytes. Assumed: locally that hurts
only the person or session that ran it. Therefore `tq serve` refuses `query` unless started
with `--allow-query`. To close: run `query` in a child process with a memory limit.

**Attached repositories are not a sandbox.** A local store is used only from repositories
on its `attached` record, which stops a repository from someone else reaching your backlog
by naming it in `.tq.toml`. A session told to go around it can still read the database file
directly or append to the record, and settings that set `TQ_DATA_DIR` or `TQ_SERVER` are
not covered. `TQ_PROJECT` is checked only when the working directory is inside a git
repository. Served mode has no such check; the token is the gate.

**Retry cap at session end.** A third bounce caused by the session-end hook raises the
retry-cap problem before the same session can resume and take the task back, and resume is
blocked by any later event on the task. Left as is, on the assumption that this is rare and
cheap: a person answers the problem and the task returns to the queue. To close: leave a
release by the session-end hook out of the count until another session has claimed the
task.

**Undo of a merge whose survivor was merged later** does not restore the `blocks` links
that the first merge moved. The merge itself is undone. To close: record moved links by
original task rather than by survivor.

**`tq init --remove` prunes what it leaves empty.** In a settings file it prunes containers
that its removal leaves empty, so an empty list that stood on one of init's paths before
`init` is not restored; it also prunes empty directories that existed before `init`.
Assumed: an empty list or directory carries no meaning a person would miss. To close:
record in the setup what existed before `init` and prune only what it created.

**Installer notes that remain incomplete.** `init` reads existing settings and prints notes
when they widen what a session may do. A third adversarial review found gaps that were
reported and not fixed: the environment note does not name `SHELLOPTS` with `PS4` (which
run code in every bash command, like `BASH_ENV`, which it does name); the wider-grants note
misses some allow patterns that cover person-only commands (such as `Bash(tq se*)`);
`init --no-allow` reports a Codex rule file it did not read; a `.codex/config.toml` that is
a directory gets no note. None of these makes `init` write, delete or grant beyond its
targets; they are reports that say too little about a hostile repository. To close: extend
the note checks in `internal/setup` with these cases and their tests.

**A repository nested inside an attached one uses the outer backlog.** A git repository
inside an attached one (a submodule, a clone under `vendor/`) that has no project file of
its own resolves to the outer `.tq.toml`, and the attach check follows the project file's
repository, so the nested one is let in. Found in a security review and not fixed. To
close: check the repository of the working directory as well as that of the project file.

**The attach record keeps a repository by the path of its git directory.** A different
repository cloned later to the path of a deleted, attached one is let in. Found in a
security review and not fixed. To close: record an identity that survives a new clone at
the same path, such as a marker file written into the git directory at attach time.

**`digest --push` sends titles and outcomes as stored.** A Slack-style receiver reads
`<!channel>` and `<URL|label>` written by another session as a mention and a labelled link.
Found in a security review and not fixed. To close: escape `<`, `>` and `&` in the `text`
field, as Slack's own formatting rules ask.

**A server started without `--allow-query` still suggests `tq query`.** The hints of a
not-found error and of a failed duplicate check name `tq query`, which that server refuses.
To close: leave the query hint out when the client talks to a server that refuses it.

**A reverse proxy in front of a loopback server must send the `Host` header of the address
it forwards to.** On a loopback address the server answers only to a loopback `Host`, so
that a web page cannot drive it; a proxy that passes on the public name is refused. This is
by design and stated in `tq serve --help` and `docs/tracker.md`; there is nothing to close unless
the server learns a list of accepted names.

**The loop: what it knowingly does not do.** `sort` is not pre-allowed (DECISIONS,
"Context health, slice one"), so a session that is asked to sort at the end of a turn is
held at a prompt for every `tq sort`, until the person has allowed it in settings of
their own; `init` says how in its last lines, the plugin says nothing. Two sends of one item
make two entries only when the first was killed after it wrote to the home and before the buffer
recorded it: the reservation runs out after two minutes, and nothing says that the item is there.
Two agents that put one item into a tool themselves and record it with `--placed` can still both
do so. A `gh` that is cut off after 30 seconds may
have made the issue; the next send looks for it by itself, among the 100 newest. In a cloud session
of Claude pull requests count among those 100. Codex has no Stop hook, so a
Codex session is told about leftovers by the brief, the skill and `AGENTS.md` alone. The
Stop hook that `init` writes for Claude Code is a shell one-liner like its other two, which
PowerShell cannot run (see "Windows" above); the plugin's are not. That entry stays in
the settings when a repository leaves the loop, where it does nothing. The skill names the
kinds of the preset, so a repository that changes its kinds has a skill that is out of
step until someone edits it. A lock file `NAME.lock` that a killed writer left beside a
Markdown home holds other writers off for 30 seconds. `--placed` takes an address or an
absolute path at its word. So does `--answer` with the name an agent gives: that a person said
it cannot be checked. A session can take back a question that it noted less than ten minutes
ago, by changing the kind, until the end of a turn has listed it. A person who types in the
terminal of an editor is taken for an agent where the Claude Code extension runs, because it sets
`CLAUDECODE` there (its documentation says so; not tried), and is refused what only a person may
do, such as dropping a question; `TQ_ACTOR_KIND=person` says otherwise. The plugin's skill is the
loop's in a repository without a rules file too, where `tq sort` is refused. Leftovers that are
still unsorted when a repository leaves the loop stay in `buffer.db`, and no command shows them
until the rules file is back. Whether an entry in a file got lost is told by its first line, so one
whose title somebody has rewritten, or that was moved to another file, comes back into the brief
although it is there, and so does a task that was finished and taken out of its file before it was
merged; `--done` settles each. Of two entries with the same title and day, one stands for both. An
entry that lies uncommitted for more than 14 days is not kept any longer. A send that lacks both
a kind and an owner is told about the kind first and about the owner on the next try. And a rules file is read whole by every command, the Stop hook
after every turn included: one of 8 KiB that is written to be slow to parse costs each of
them a fraction of a second.

**Windows: four small gaps.** A person in the window Git Bash opens is taken for an agent,
because that window is no console, and is refused the same as in an editor's terminal (see "The
loop" above); `TQ_ACTOR_KIND=person` says otherwise. In `init`, a
missing parent directory can be reported as something in the way, because Windows gives a
path that cannot be found the same error number as a file where a directory belongs. A
sandbox grant spelt in other letter case than the home directory (`c:\users\...`) is not
recognised as wider than what `init` writes. And the system's own error texts end in a full
stop there, so a message that quotes one before its own full stop shows two.

**Every command starts slowly on a Windows machine set to UTC.** Windows calls that zone
"Coordinated Universal Time" and Go's table of zone names has it as "UTC", so Go looks for
the name in the registry and reads every time zone there. The TOML library asks for the local
zone when it is loaded, so every command pays, `tq version` too: on the workflow's runner a
start took 44 ms with that zone and 16 ms with another. By Go's source the same search runs
where Windows gives the zone's name in a language other than English; that was not measured.
The build machine, on Georgian time, does not have it (0.6 ms). To close: a TOML library that
asks for the zone when it needs it, or the name added to Go's table.

### The three weights

- **A program that writes back an old description can still wipe a detail.** Tried on github.com on
  2026-12-24 with issue 73: details arrived, three sessions at once lost none, and a change that
  somebody else made between tq's read and its write was put back. But whoever reads a description,
  waits, and then writes it back whole takes out what came in between, and tq is gone by then.

## Solved along the way

**The scenario tests took five to more than ten minutes on `windows-latest`** and under two
on `ubuntu-latest` (issue 6). The cause, found on 2026-12-22, is the runner's time zone, UTC,
with the search described under "Known limits": 28 ms in every process, and the tests start
about 7,900. On one runner, with only the zone changed, 28 of the 110 tests (1,486
processes) went from 99 s to 57 s, and the start of `tq` from 44 ms to 16 ms and back to 44
when the zone was put back. The workflow now sets a zone with the same offset and a name Go
knows. Medians, measured that day:

| | `windows-latest` | `ubuntu-latest` | build machine, Windows | build machine, WSL |
|---|---|---|---|---|
| start of an empty Go program | 9 ms | 1.2 to 1.6 ms | 14.5 ms | 1.6 ms |
| start of `tq` (`tq version`) | 38 to 54 ms, other zone 16 ms | 4.3 to 5.3 ms | 21 ms | 5.4 ms |
| `add`, local mode | 87 to 92 ms | 11.5 ms | 37 ms | 17 ms |
| the same with SQLite's flush off | 58 to 75 ms | 10 ms | 34 ms | not measured |
| the 110 tests, summed, before the change | 521 s | 65 s | not measured alone | not measured alone |

What is left of the difference is the start of a process, which costs more on Windows for any
program, and the flush: a local command that writes flushes three times, because it is the
last to close the store. Ruled out: antivirus on the runner, where real-time protection is
off and both drives are excluded; the size of the binary, since a stripped one starts no
faster; and tests that fill stores statement by statement, as the ranker's did, since the
scenario tests write only through commands. With the temporary directory on the runner's
faster drive `D:` the tests took 490 s instead of 521, less than two runs differ by, so it
stays where it is. On the build machine antivirus is on and was not measured apart: the first
start of a new copy of `tq` takes 1.1 s there and the next 20 ms, but a run makes only a few.

**Windows could open no store.** The address handed to SQLite put a drive letter where the
host of a `file:` URI belongs. `tq init` wrote its files and then failed on the store, so a
repository looked set up and was not. Fixed with the rest of the Windows work on 2026-12-21;
three faults (this one, a test binary built without `.exe`, and a test server stopped with
a signal Windows lacks) accounted for all but 44 of the 385 failing tests.

**Two races that showed under load on Windows**, found and fixed on 2026-12-22. A first
command could be refused in its own repository when another first command wrote the record of
attached repositories and made the store between its two looks (one of twenty commands, in a
run on `main`). And a writer of a Markdown home that had queued for more than half a second
gave up at the first "access is denied", which Windows says of a lock that is being removed at
that moment; its item stayed in the buffer as one that failed to send. Each has a test that
plays the order exactly.

**No Go toolchain on the machine.** Installed Go 1.27 with Homebrew after asking.

**Sub-agent worktree isolation was unavailable** because the session started before the
repository existed. Work was split over hand-made git worktrees under `.worktrees/`
(ignored by git) instead. No effect on the product.

**Five findings from automated security review during the build**, all fixed in design and
code: an over-broad pre-approved command rule and sandbox grant; a server address read from
the committed project file; a token sent over plain http; `init` writing through symbolic
links; terminal escape sequences in printed task text. See `DECISIONS.md`.

**Planner statistics made `add` slow.** Statistics gathered on a store with one task gave
plans that later made `add` take seconds. The store now gathers none (no `PRAGMA optimize`,
no `ANALYZE`), drops `sqlite_stat1..4` from a file that has them, pins the plan of every
hot statement, and tests those plans under statistics that mislead in both directions.

**The first ranker stopped different work.** After attacks showed it stopping ordinary
tasks with short titles (7 of 40 filings in a constructed backlog), its rules were narrowed
and the eval gained the replay that files every task one by one.

**A new store could be refused as foreign.** `Open` read the schema version and the table
list in two statements, and when many processes opened a new store at once another could
commit the schema between them. It now reads both in one snapshot.
