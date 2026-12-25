![Bycatch. A net in dark water catches ten small things, and they turn orange. Three stay and join a list, the others fall through as empty outlines. The list gets long, and the net hangs heavy. After the words “Yes to all but 3” most of the list drops out, what matters goes home, and the net springs back](brand/header.webp)

# Bycatch

**Your coding agent notices a lot. Bycatch keeps what matters, and your backlog clean.**

While it works, your agent notices things it doesn't finish: a flaky test, a decision made along the way, an idea, a
question for you. Some of it is worth keeping, and is gone when the session ends. The rest lands on a list, sometimes
twice, until nobody reads the list.

Bycatch catches these things, and has the agent sort them before anything is filed: is it on the list already, would
anybody miss it? What matters goes to where your project keeps such things. A small detail becomes one line under a
larger task. The rest is dropped, and can come back for 14 days.

It helps with the list you already have, too: the agent goes through it and says what can go. Nothing there goes
without your yes.

It works with Claude Code and Codex, on macOS, Linux and Windows. It is an early version:
the way it stores its inbox can still change. The [changelog](CHANGELOG.md) says when it does.

This page and `docs/` can be ahead of the version you install: what is only here so far stands under "Unreleased" in the
changelog. The [guide beside the downloads](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md)
always fits the newest version.

```sh
brew install ostrenkiy/tap/bycatch     # Windows: see Install below
cd your-project && bycatch init        # asks where each kind of thing should go
```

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
as an idea in a reply or on a page. That then waits in Bycatch for your yes or no, with the agent's advice.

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

`bycatch health` checks a task list for what usually goes wrong: old, vague, there twice, or with no word on when it is
done.

## What it does not do

- **It replaces none of your tools.** GitHub Issues, Linear, Jira, Notion or plain files stay the place
  where things live. Bycatch is only the inbox in front of them, and it has to drain.
- **It has no account and no usage statistics, and it calls no model.** The inbox is a file on your
  computer. An item leaves it when it is sorted into a place you chose, and nothing else does, unless you
  set up [a server of your own](docs/shared-inbox.md) for several computers.
- **It deletes nothing behind your back.** A clean-up is a proposal, and it waits for you.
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

`bycatch init` looks at what the project uses already (its Git remote, its files of decisions, the
connectors named in its settings), advises a home for each kind with the reason, and asks. Nothing
is chosen silently: until somebody chooses, such items wait in the inbox, and the agent asks at the
first sort. A home is one of these:

- **Any tool your agent can reach**, such as Linear, Jira, GitLab, Notion or Confluence:
  `bycatch init --tasks "Linear, team Web"`. The agent creates the item with its own connector, and Bycatch
  records the address. Bycatch holds no password and calls no such tool itself.
- **Files in the repository**, which Bycatch writes, one for each entry, so that branches merge without a
  conflict: `bycatch init --decisions files`.
- **GitHub Issues**, which Bycatch makes through your own `gh`: `bycatch init --tasks github`.

**If you want to say yes first**, run `bycatch init --ask-first task,idea`. Your agent then prepares such
items and asks you. You answer in the chat, for one or for all of them, and only what got your yes is filed.

`bycatch init --home KIND=HOME` chooses for one kind. The choices are lines in `.bycatch.rules.toml`, where a
person can change them. What makes a home fit is in
[docs/DESIGN.md](docs/DESIGN.md#what-makes-a-home-fit).

## Install

1. **Once per machine.** `brew install ostrenkiy/tap/bycatch` on macOS and Linux, Scoop on Windows, or a file
   with an installer: [getting started](docs/getting-started.md) has the steps, and what to expect in
   the first session. From a checkout, with Go 1.27: `make build`, then copy `bin/bycatch` to a directory on
   the PATH that Claude Code or Codex starts with. On Windows, where there is no `make`, run
   `go build -o bycatch.exe ./cmd/bycatch`; the hooks need Git Bash there. `gh`, signed in, is needed only if a
   kind is to go to GitHub Issues.
   **Only Claude Code, and no installing?** `claude plugin install bycatch --marketplace ostrenkiy/homebrew-tap`
   brings everything, the program included. Then run `/bycatch:setup` in each repository instead of step 2.
   The program is there for Claude; for your own terminal and for Codex, install it as above.
2. **Once per repository.** At its top run `bycatch init`, choose where things go, and commit. Then start
   Claude Code there and accept the prompt to trust the folder.
3. **If you want no prompt for each sort**, add `"Bash(bycatch sort *)"` to `permissions.allow` in
   `.claude/settings.local.json`, and on Windows `"PowerShell(bycatch sort *)"` too. `init` leaves that to you, because a sort can put
   an item where others read it, such as on GitHub.

To take Bycatch out of a repository, sort what is in the inbox, since nothing shows it afterwards; then run
`bycatch init --remove` and delete `.bycatch.rules.toml`. A repository that uses the old task tracker keeps
it when `bycatch init` runs again; `bycatch init --loop` gives it the inbox.

## More

- [CONTRIBUTING.md](CONTRIBUTING.md): how to report a problem, build Bycatch and change it.
  [SECURITY.md](SECURITY.md): how to report a security hole in private.
- [docs/tracker.md](docs/tracker.md): the task tracker Bycatch started as, which a new repository
  gets with `bycatch init --tracker`; also every command, `bycatch health`, serve mode, security, data,
  uninstall and development.
- [docs/shared-inbox.md](docs/shared-inbox.md): one inbox for several computers and Claude's cloud
  sessions, on a server of your own.
- [docs/hosted-service.md](docs/hosted-service.md): the machine of the one hosted service, for whoever runs it.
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
