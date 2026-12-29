![Bycatch. A net in dark water catches ten small things, and they turn orange. Three stay and join a list, the others fall through as empty outlines. The list gets long, and the net hangs heavy. After the words “Yes to all but 3” most of the list drops out, what matters goes home, and the net springs back](brand/header.webp)

# Bycatch

**Your coding agent notices a lot. Bycatch keeps what matters.**

While it works, your agent notices things it doesn't finish: a flaky test, a decision made along the way, an idea, a
question for you. Some of it is worth keeping, and is gone when the session ends. The rest lands on a list, sometimes
twice, until nobody reads the list.

Bycatch catches these things, and has the agent sort them before anything is filed: is it on the list already, would
anybody miss it? What you asked for, and what hits the people who use your project, goes to where you keep such things. A detail
of a larger task becomes one line there. The rest is dropped, and can come back for 14 days.

It helps with the list you already have, too: the agent goes through it and says what can go. Nothing there goes
without your yes, but for a task that is plainly over: finished, there twice, or something you have decided against. Your agent
closes that one and tells you.

It works with Claude Code and Codex, on macOS, Linux and Windows. It is an early version:
the way it stores its inbox can still change. The [changelog](CHANGELOG.md) says when it does.

This page and `docs/` can be ahead of the version you install: what is only here so far stands under "Unreleased" in the
changelog. The [guide beside the downloads](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md)
always fits the newest version.

```sh
curl -fsSL https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.sh | sh
```

```powershell
irm https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.ps1 | iex
```

The first line is for macOS and Linux, the second for Windows. It installs one program, says what it will change,
and asks where it should work: only in projects you pick, and silent in all others, or in all of them. No file is added to any project. `bycatch setup --remove` takes everything out again.

**Try this first.** Restart your agent and, in a project you picked, say:

> Look back at my old sessions with Bycatch.

It reads your chats of the last 30 days about one project, checks what it finds against the code, and shows at most ten things that
came up and were never done. You say which to keep. Nothing is read before you choose the project.

## Four sentences

Say them to your agent, in your own words. There is no command to learn.

| You say | What happens |
| --- | --- |
| **For later: let people pay by invoice** | It goes onto your task list, with your reason. If the list is not on your computer, or if you want it so, your agent asks for a yes first. |
| **What now?** | Your agent says what waits for you, and what comes first. |
| **Look back at my chats** | It finds what came up in the last 30 days and was never done. You say what to keep. |
| **Clean up my list** | It proposes what can go. Only what gets your yes happens. |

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

You can look into the net at any time, in colour:

```
$ bycatch sort
◆ 2 in the net   ◈ 1 waits for you

  ◈ B-4  May the export hold e-mail addresses?
         question · 1d · The new export would show them
  ◆ B-1  Retry the payment webhook
         task · 1d · A failed payment is never tried again

Answer       bycatch sort B-4 --answer TEXT
Your agent is asked to sort the rest before it stops.
```

Whatever is still unsorted, the next session sees at its start:

```
Bycatch leftovers · 1 unsorted · 0 waiting for a person
  B-1  <1m  task      "Retry the payment webhook"
```

Once in a session, and again when it goes on for hours, the agent is also asked what it only told you, such
as an idea in a reply or on a page. A wish of yours goes onto your list. The rest waits in Bycatch for your yes or no, with the agent's advice.
It is offered to you once. Only a fault that hits somebody who uses your project comes back on a later day, until you answer.

Before a session changes something, it checks a few old tasks near its work, so that finished ones leave the list.

You do not have to type any of this. You see the results where you look anyway: in your tracker, in your
documents, or as a question in the chat.

## Cleaning up

A list grows with every note, and the old ones stay. Ask your agent, in your own words:

> Clean up our task list.

It reads the list, the code and your decisions, and sends you one message that fits on a phone. This is
one for a made-up shop, shortened:

> **Clean-up (only task): 40 before, 23 after, 2 moved to another list**
> 1. **Close what the app and PayPal needed** (9 items): The shop dropped both in November.
> 2. **Close what is built already** (3 items): The code does it, such as the CSV file.
> 3. **Join tasks that are there twice** (3 items): Double refunds, umlauts in search, big pictures.
> 4. **Move two ideas to the ideas list** (2 items): Nobody asked for them yet.

You answer "yes to all but 3", or "show 1" to see what is in it. Only what got your yes happens, and "take back 2"
undoes a change later. It works with any place your agent can read. Bycatch offers it by itself after 20 new entries,
or has one prepared every week if you ask for that.

## What it does not do

- **It replaces none of your tools.** GitHub Issues, Linear, Jira, Notion or plain files stay the place
  where things live. Bycatch is only the inbox in front of them, and it has to drain.
- **It has no account and no usage statistics, and it calls no model.** The inbox is a file on your
  computer. An item leaves it when it is sorted into a place you chose, and nothing else does, unless you
  set up [a server of your own](docs/shared-inbox.md) for several computers.
- **It deletes nothing behind your back.** A clean-up is a proposal, and it waits for you. In between, your agent closes a task by
  itself only if the code proves it finished, it is there twice, or you or the project's own documents have decided against it, and it tells you.
- **It keeps no trash.** An item needs a reason to be noted, and an owner to go home. A detail
  that changes how a larger item is done becomes one line there. What was dropped can be brought back for 14 days.

## Where things go

Every item has a kind, and every kind has a **home** that a person chose:

| Kind | What it is | What suits it |
| --- | --- | --- |
| task | work someone should do, and whatever you want, for some day too; it also needs `--done-when` | a tracker, where the work closes it |
| idea | something that might be worth doing, and that nobody asked for | the list of the tasks, or a place that you name |
| decision, fact | what was chosen and why; how something is | files beside the code, or a wiki |
| question | only a person can settle it | it stays in the inbox until they answer |
| rule, procedure, plan | for every session; for a recurring job; for one change | the instruction file, a skill, the change |

Your agent asks where when the first one comes up, for this project or for all of yours. `bycatch setup --tasks HOME`
says it before. `bycatch init` asks it for one repository and writes the answer into files that a team
shares. Until you have answered, notes wait in the inbox. A home is one of these:

- **Any tool your agent can reach**, such as GitHub Issues, Linear, Jira, GitLab, Notion or Confluence:
  `--tasks github`, or `--tasks "Linear, team Web"`. The agent creates the item with its own connector or command, and
  Bycatch records the address. Bycatch holds no password and calls no such tool itself.
- **Files in the repository**, which Bycatch writes, one for each entry, so that branches merge without a
  conflict: `--decisions files`.

**You say yes before tasks and ideas leave the computer**, unless you choose otherwise with `--ask-first none`. Your
agent prepares such items and asks you. You answer in the chat, for one or for all of them, and only what got your yes
is filed. In a repository with files of its own, `bycatch init --ask-first task,idea` switches this on.

`--home KIND=HOME` chooses for one kind.

## Install

The line at the top does all of it. [Getting started](docs/getting-started.md) has the steps in detail and what to
expect in the first session. Other ways to the same result:

- **Homebrew or Scoop:** `brew install ostrenkiy/tap/bycatch`, or Scoop on Windows, then `bycatch setup`.
- **Only Claude Code:** `claude plugin install bycatch --marketplace ostrenkiy/homebrew-tap` brings everything, the
  program included. Then type `/bycatch:setup`.
- **From a checkout,** with Go 1.27: `make build`, then copy `bin/bycatch` to a directory on the PATH that Claude Code
  or Codex starts with. On Windows, where there is no `make`, run `go build -o bycatch.exe ./cmd/bycatch`.

On Windows the hooks need Git Bash.

**With an inbox on a server or in an account,** each repository needs your yes once on each computer. Your agent asks.

**For a team,** run `bycatch init` at the top of a repository, choose where things go, and commit. Those files count
there for everybody who has Bycatch, before the settings of each computer. Together with the setup of a
computer nothing happens twice.

**If you want no prompt when a note is sent home**, add `"Bash(bycatch sort *)"` to `permissions.allow` in your own settings. The
setup leaves that to you, because a sort can put an item where others read it, such as on GitHub.

`bycatch setup --remove` takes Bycatch out of your settings, and the program too if the line above installed it. Your
notes stay. In a repository with files of its own, sort what is in the inbox first; then run `bycatch init --remove`
and delete `.bycatch.rules.toml`. A repository that used the old task tracker gets
the inbox with `bycatch init`, and `bycatch export` writes out what is left in the tracker.

## More

- [CONTRIBUTING.md](CONTRIBUTING.md): how to report a problem, build Bycatch and change it.
  [SECURITY.md](SECURITY.md): how to report a security hole in private.
- [docs/security.md](docs/security.md): what Bycatch may do, where your notes lie, and how to take it out.
  [docs/development.md](docs/development.md): building and testing.
- [docs/shared-inbox.md](docs/shared-inbox.md): one inbox for several computers and Claude's cloud
  sessions, on a server of your own.
- [docs/hosted-service.md](docs/hosted-service.md): the machine of the one hosted service, for whoever runs it.
- [docs/DESIGN.md](docs/DESIGN.md): how Bycatch is built; section 11 is the inbox and how it drains, called
  "the loop" there.
- [docs/slice-one-plan.md](docs/slice-one-plan.md): what the inbox was built from.
- [docs/codex-plugin.md](docs/codex-plugin.md): the Codex plugin, and what Codex allows.
- [docs/decisions/](docs/decisions/) and, up to 24 December 2026, [DECISIONS.md](DECISIONS.md): choices and their reasons. [PROBLEMS.md](PROBLEMS.md): what is not
  verified, and known limits.

Bycatch is free, and so is a server you run yourself, for teams too. **What is free now stays free.** A server
that we run for you may cost money one day; there is none today.

Apache-2.0 ([LICENSE](LICENSE)); compiled-in modules are in [THIRD_PARTY.md](THIRD_PARTY.md).
