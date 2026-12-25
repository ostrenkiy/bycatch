# Bycatch

Your coding agent notices things it doesn't finish: a flaky test, a decision made along the way, an
idea, a question for you. Then the session ends, and they are gone. **Bycatch catches them, makes the agent
sort them, and sends each one to where your project already keeps such things.**

It works with Claude Code and Codex, on macOS, Linux and Windows. It is an early version:
the way it stores its inbox can still change. The [changelog](CHANGELOG.md) says when it does.

```sh
curl -fsSL https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.sh | sh
```

```powershell
irm https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.ps1 | iex
```

The first line is for macOS and Linux, the second for Windows. It installs one program, says what it will change,
and asks one question: where tasks should go. Then every Git repository on the computer has an inbox, with no file
added to any. `bycatch setup --remove` takes everything out again.

## What it looks like

While it works, the agent notes what it will not finish:

```
$ bycatch add "Prices are stored in cents" --why "Rounding lost a cent in two reports" --kind decision
+ B-2 noted as a decision, unsorted
```

Before it stops, it is asked once to sort what it noted. It does each item, sends it home, or drops it:

```
$ bycatch sort B-2 --send --owner ana
+ B-2 sent to docs/decisions/2026-12-25-prices-are-stored-in-cents.md
```

Whatever is still unsorted, the next session sees at its start:

```
Bycatch leftovers · 1 unsorted · 0 waiting for a person
  B-1  <1m  task      "Retry the payment webhook"
```

Once in a session, and again when it goes on for hours, the agent is also asked what it only told you, such
as an idea in a reply or on a page. That then waits in Bycatch for your yes or no, with the agent's advice.

You type none of this yourself. You see the results where you look anyway: in your tracker, in your
documents, or as a question in the chat.

## What it does not do

- **It replaces none of your tools.** GitHub Issues, Linear, Jira, Notion or plain files stay the place
  where things live. Bycatch is only the inbox in front of them, and it has to drain.
- **It has no account and no usage statistics, and it calls no model.** The inbox is a file on your
  computer. An item leaves it when it is sorted into a place you chose, and nothing else does, unless you
  set up [a server of your own](docs/shared-inbox.md) for several computers.
- **It keeps no trash.** An item needs a reason to be noted, and an owner to go home. A small detail
  becomes one line under a larger item. What was dropped can be brought back for 14 days.

## Where things go

Every item has a kind, and every kind has a **home** that a person chose:

| Kind | What it is | What suits it |
| --- | --- | --- |
| task | work someone should do; it also needs `--done-when` | a tracker, where the work closes it |
| idea | something that might be worth doing | a tracker or a wiki |
| decision, fact | what was chosen and why; how something is | files beside the code, or a wiki |
| question | only a person can settle it | it stays in the inbox until they answer |
| rule, procedure, plan | for every session; for a recurring job; for one change | the instruction file, a skill, the change |

`bycatch setup` asks this once for the computer. You can leave it open: then such items wait in the inbox, and the
agent asks at the first sort. `bycatch init` asks it for one repository and writes the answer into files that a team
shares; it also looks at what the project uses already (its Git remote, its files of decisions, the connectors
named in its settings) and advises a home for each kind. Nothing is chosen silently. A home is one of these:

- **Any tool your agent can reach**, such as Linear, Jira, GitLab, Notion or Confluence:
  `--tasks "Linear, team Web"`. The agent creates the item with its own connector, and Bycatch
  records the address. Bycatch holds no password and calls no such tool itself.
- **Files in the repository**, which Bycatch writes, one for each entry, so that branches merge without a
  conflict: `--decisions files`.
- **GitHub Issues**, which Bycatch makes through your own `gh`: `--tasks github`.

**You say yes before tasks and ideas leave the computer**, unless you choose otherwise with `--ask-first none`. Your
agent prepares such items and asks you. You answer in the chat, for one or for all of them, and only what got your yes
is filed. In a repository with files of its own, `bycatch init --ask-first task,idea` switches this on.

`--home KIND=HOME` chooses for one kind. What makes a home fit is in
[docs/DESIGN.md](docs/DESIGN.md#what-makes-a-home-fit).

## Install

The line at the top does all of it. [Getting started](docs/getting-started.md) has the steps in detail and what to
expect in the first session. Other ways to the same result:

- **Homebrew or Scoop:** `brew install ostrenkiy/tap/bycatch`, or Scoop on Windows, then `bycatch setup`.
- **Only Claude Code:** `claude plugin install bycatch --marketplace ostrenkiy/homebrew-tap` brings everything, the
  program included. Then type `/bycatch:setup`.
- **From a checkout,** with Go 1.27: `make build`, then copy `bin/bycatch` to a directory on the PATH that Claude Code
  or Codex starts with. On Windows, where there is no `make`, run `go build -o bycatch.exe ./cmd/bycatch`.

On Windows the hooks need Git Bash. `gh`, signed in, is needed only if a kind is to go to GitHub Issues.

**For a team,** run `bycatch init` at the top of a repository, choose where things go, and commit. Those files count
there for everybody who has Bycatch, before the settings of each computer. Together with the setup of a
computer nothing happens twice.

**If you want no prompt for each sort**, add `"Bash(bycatch sort *)"` to `permissions.allow` in your own settings. The
setup leaves that to you, because a sort can put an item where others read it, such as on GitHub.

`bycatch setup --remove` takes Bycatch out of your settings, and the program too if the line above installed it. Your
notes stay. In a repository with files of its own, sort what is in the inbox first; then run `bycatch init --remove`
and delete `.bycatch.rules.toml`. A repository that uses the old task tracker keeps it; `bycatch init --loop` gives
it the inbox.

## More

- [CONTRIBUTING.md](CONTRIBUTING.md): how to report a problem, build Bycatch and change it.
  [SECURITY.md](SECURITY.md): how to report a security hole in private.
- [docs/tracker.md](docs/tracker.md): the task tracker Bycatch started as, which a new repository
  gets with `bycatch init --tracker`; also every command, `bycatch health`, serve mode, security, data,
  uninstall and development.
- [docs/shared-inbox.md](docs/shared-inbox.md): one inbox for several computers and Claude's cloud
  sessions, on a server of your own.
- [docs/DESIGN.md](docs/DESIGN.md): how Bycatch is built; section 11 is the inbox and how it drains, called
  "the loop" there.
- [docs/SPEC.md](docs/SPEC.md) and [docs/slice-one-plan.md](docs/slice-one-plan.md): what the
  old tracker and the inbox were built from.
- [docs/codex-plugin.md](docs/codex-plugin.md): what a Codex plugin would need.
- [docs/decisions/](docs/decisions/) and, up to 24 December 2026, [DECISIONS.md](DECISIONS.md): choices and their reasons. [PROBLEMS.md](PROBLEMS.md): what is not
  verified, and known limits.

Bycatch is free, and so is a server you run yourself, for teams too. **What is free now stays free.** A server
that we run for you may cost money one day; there is none today.

Apache-2.0 ([LICENSE](LICENSE)); compiled-in modules are in [THIRD_PARTY.md](THIRD_PARTY.md).
