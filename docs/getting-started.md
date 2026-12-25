# Getting started with Bycatch

A coding agent notices things it does not finish: a flaky test, a decision made along the way, an
idea, a question for you. The session ends, and they are gone. Bycatch is an inbox for them. The agent
notes each one, is asked at the end of its turn to sort what it noted, and the next session starts
with a list of what is still open. Sorted items go to the tools your project already uses. When a list there
has grown too long, the agent helps you [clean it up](#clean-up-a-list).

You need a Git repository, and [Claude Code](https://code.claude.com/docs/en/setup) or
[Codex](https://learn.chatgpt.com/docs/codex/cli). On Windows you also need
[Git for Windows](https://git-scm.com/downloads/win).

The quickest way is to let your agent do it. In a repository of yours, tell Claude Code or Codex:

> Install Bycatch and set it up for this project. The guide is at
> https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md

Agents: read [this part](#if-you-are-an-agent) first.

## 1. Install Bycatch

**Mac and Linux**, with [Homebrew](https://brew.sh):

```sh
brew install ostrenkiy/tap/bycatch
```

**Windows**, with [Scoop](https://scoop.sh):

```powershell
scoop bucket add bycatch https://github.com/ostrenkiy/homebrew-tap
scoop install bycatch/bycatch
```

**Only Claude Code, and nothing in your own terminal?** Then [the plugin](#the-plugin-for-claude-code) is
one line and brings the program with it.

If you use neither, there is [another way](#without-homebrew-or-scoop) at the end. If you had Bycatch before,
installed in another way, delete that one first: it can hide the new one.

Homebrew can print a lot here. It may update itself and other packages first, clean up old copies, and
warn at length about untrusted taps. None of that is about Bycatch, and the installation goes on.

Open a new terminal and check it:

```sh
bycatch version
```

## 2. Set up a repository

At the top of a repository of yours:

```sh
bycatch init
```

It adds a few files: `.bycatch.toml` and `.bycatch.rules.toml`, the hooks and a skill for Claude Code and
Codex, and a short block in `AGENTS.md`. Then it looks at what your project uses and advises where
each kind of item could go. You choose. Some examples:

| Your project | A choice that fits |
| --- | --- |
| Tasks in Linear, notes in the repository | `bycatch init --tasks "Linear, team Web" --decisions files` |
| Hosted on GitLab, issues there | `bycatch init --tasks "GitLab issues" --decisions files` |
| Hosted on GitHub, issues there | `bycatch init --tasks github --decisions files` |
| Notes and tasks in Notion | `bycatch init --tasks "Notion, the Tasks database" --decisions "Notion, page Decisions"` |
| No tracker, a project of your own | `bycatch init --tasks files --decisions files` |

Files Bycatch writes itself. For any other tool, GitHub included, it tells the agent what to put there, and the agent uses the
connection it has to that tool: a connector, or a command such as [`gh`](https://cli.github.com), signed in as you.
If the agent has none, choose files for now. In our tests with Linear, Notion and Jira
Claude Opus 5.6 and Sonnet 5.6 sorted every note right; the small Haiku 5.5 made duplicates and shortened texts, so
use a larger model for sorting. You can also leave the choice open: the
agent asks you when it sorts the first item.

Commit the files. For people on your team who do not have Bycatch, the hooks do nothing.

## 3. Your first session

**Claude Code.** Start it in the repository and accept the question whether you trust the folder.

**Codex.** Start it in the repository, trust the project, type `/hooks` and trust the entries of Bycatch.
Codex does not run them before that.

Then try:

> Look through this project for one thing worth fixing later. Note it with Bycatch, and do not fix it.

- The agent runs `bycatch add` with a title and a reason.
- When its turn ends, it is asked once to sort what it noted. In Claude Code you see that as one line.
- It does the item, sends it to the place you chose, or drops it. You are asked before `bycatch sort` runs,
  because that can put text where others read it. Codex may first say that the command was refused:
  its sandbox does not let it reach the inbox. Allow it to run outside the sandbox.
- Whatever stays unsorted is on the list that your next session starts with.

**Your agent files leftovers by itself and tells you.** To be asked first, run `bycatch init --ask-first
task,idea`, or `all`. It then prepares them, lists them in its reply, and files what you say yes to.

**You settle everything in the chat.** What waits for you comes up at the end of a reply, three at most, each with
what the agent would do and why:

> **◈ 2 wait for you**
> 1. **Offer a dark theme?** Two users asked this week. I'd put it on the list, it is a day's work. (B-4)
> 2. **Two buttons say the same.** I'd drop it: the form goes away next week. (B-7)

Answer as you like: "yes", "yes to 1, drop 2", "1 later, and tell me more about 2". Ask "what waits for me?" to go
through the rest. Once a day a session offers that by itself.

After that there is nothing to remember: work as usual. To look yourself, run `bycatch sort` for the list
with its reasons.

## Clean up a list

Say "clean up our task list". Your agent reads it and sends one message: how many items there are before and after, and
at most seven numbered changes with the reason and what gets lost. Answer as you like: "yes to all but 3", "show 2",
"yes, but keep the one about French". Nothing changes before your yes, and "take back 1" undoes a change later.

Bycatch offers this by itself after 20 new entries. If your list is long from the start, a session offers it right away. For
a list in GitHub, Linear or another tool your agent counts the open tasks itself, once, and speaks up from 20. "Clean up this
project every week" has the message prepared for you; `bycatch groom --help` says how.

## If Bycatch made your GitHub issues until now

Up to v0.5.1 Bycatch made them itself, through `gh`. After the update your agent makes them, as it does in Linear or Jira. You
need not change anything: your `.bycatch.rules.toml` stays as it is, also for people who update later. What is different:

- **Claude Code or Codex may ask you before it writes to GitHub**, because it is now the agent that does. It needs a GitHub connector, or
  `gh` signed in.
- **"What waits for me?" and `bycatch health` no longer read GitHub themselves.** Ask your agent: it brings the
  open issues, and Bycatch says how. `bycatch health --online` is gone.
- **Types, labels and the day to look again still apply.** Bycatch tells the agent to set them.
- **Details under an issue** are added by the agent too. Bycatch no longer looks for issues that are worded alike, so the agent
  searches before it files.
- **It costs a little more, and depends on the model.** In our test the larger Claude models got all 30 of 30 issues right. A small one, Haiku,
  got 19 to 22, and Bycatch itself 30. Use a larger model to sort, or read what a small one filed.
- **`bycatch sort --send` in a script of your own** no longer makes an issue. It prints what belongs in it.

## What leaves your computer

Bycatch has no account, no server of its own and no usage statistics, and it makes no calls to a model.
The inbox is a file on your computer. An item leaves it only when it is sorted into a place you
chose, such as a GitHub issue. Only if you set up a server of your
own does the inbox lie there instead, together with what a note keeps of the
[moment it was noted](shared-inbox.md#before-you-start-who-can-read-what). As with everything an agent reads, the items it works with are
part of its conversation with Claude or Codex.

## Update

Run `brew upgrade bycatch`, or on Windows `scoop update` and then `scoop update bycatch`. Your inbox and your
choices stay. The release notes say what is new. Update Bycatch on every computer where you work on the same
repository.

A new version can change how the inbox is stored, and an older one cannot open it after that. You need not copy
anything: before Bycatch changes an inbox it copies it, checks that the copy is whole, and says in one line where
it is. If it cannot make the copy, it says so and leaves the inbox as it was. The copies lie in the folder
`copies` beside the inbox, readable for you alone. The newest three stay, also with the text of items that you
have sorted or dropped since; delete them when you no longer want them.

To go back to the older version:

1. Close Claude Code and Codex, and install the older version from its [file](#without-homebrew-or-scoop).
2. In the folder of the project, the one above `copies`, move `buffer.db`, `buffer.db-wal` and `buffer.db-shm` to
   another place. The last two are not always there.
3. Copy the file from `copies` to where `buffer.db` was, and name it `buffer.db`. What was noted since the update is only
   in the file that you moved away.

## If you had tq

Bycatch was called `tq` up to v0.4.0. It finds what tq left, so nothing is lost and there is no hurry:

- **Your notes** stay in the folder `tq` where they are, and Bycatch goes on using it. To give the folder the
  new name, close Claude Code and Codex and rename it from `tq` to `bycatch`. [Take it out](#take-it-out)
  says where it lies.
- **The variables** that begin with `TQ_` still count where the one that begins with `BYCATCH_` is not set.

What you do, once:

1. On each computer [install Bycatch](#1-install-bycatch), then run `brew uninstall tq` or `scoop uninstall tq`.
   If you used the installer, delete `~/.local/bin/tq`, on Windows `.local\bin\tq.exe` in your user folder.
2. In each repository run `bycatch init`. It gives `.tq.toml` and `.tq.rules.toml` their new names with your
   choices in them, and replaces the skill, the hooks and the other entries of tq. Look at the change and
   commit it. Until then the hooks of that repository still call `tq` and do nothing once it is gone.
3. In Codex, type `/hooks` and trust the entries again, because they are new.
4. Change what you wrote yourself: a permission such as `Bash(tq sort *)`, a scheduled task, or a line
   about `tq` in your own `CLAUDE.md`.

Everybody who works on a repository needs Bycatch once its files have the new names: tq does not find them.
A server for several computers goes on working with both; how to move it is
[in its guide](https://github.com/ostrenkiy/bycatch/blob/main/docs/shared-inbox.md#a-server-that-still-runs-tq).

## Take it out

1. In the repository run `bycatch sort` and deal with what is still there. Then run `bycatch init --remove`,
   delete `.bycatch.rules.toml`, and commit.
2. Run `brew uninstall bycatch`, or `scoop uninstall bycatch`.
3. Your inboxes stay until you delete them: `~/Library/Application Support/bycatch` on macOS,
   `~/.local/share/bycatch` on Linux, and `.local\share\bycatch` in your user folder on Windows. The folder is
   called `tq` there if you used Bycatch under that name.

## When something is off

Ask your agent: "Is Bycatch working?" It runs `bycatch check`, and so can you, in the project in question. The
first line is the answer. Below it stand the program, Claude Code and Codex, the inbox and each place your
items go to, with one next step wherever something is wrong. It changes nothing. It also names what only you or your
agent can see, such as GitHub or Linear, or whether you trusted the hooks in Codex. `bycatch check --report` prints
a short text for a bug report, without names, paths, addresses or notes. The command came after v0.5.1: an older version
answers "unknown command", and an update helps.

- **`bycatch` is not found.** Open a new terminal. If that does not help, look at what the installation said
  in its last lines.
- **`bycatch version` shows an old version.** Another Bycatch stands in front of the new one. `which -a
  bycatch`, or `where.exe bycatch` on Windows, lists them all. Delete the one that did not come from
  Homebrew or Scoop, often `~/.local/bin/bycatch`, and open a new terminal.
- **A new session shows no list.** Restart Claude Code or Codex after installing Bycatch, and check that you
  trusted the folder, and in Codex the entries under `/hooks`. With an empty inbox the list is a single line.
- **Windows blocks the program.** Smart App Control blocks programs that are not signed. Do not turn
  it off for Bycatch; tell us instead.

## The plugin for Claude Code

One line, on macOS, Linux and Windows. Nothing else has to be installed, and Windows needs no Git Bash for
the hooks:

```sh
claude plugin install bycatch --marketplace ostrenkiy/homebrew-tap
```

Start Claude Code in a repository of yours, or type `/reload-plugins` if it is running. Then type
`/bycatch:setup`: Claude looks at what the project uses, asks you once where things should go, and records it.
Until then the plugin does nothing in that repository.

- **The program is there for Claude, not in your own terminal.** For that, and for Codex, install Bycatch as in
  [step 1](#1-install-bycatch). Both can be there; keep them at the same version.
- **Claude Code asks before each `bycatch` command,** because a plugin cannot bring permissions. To stop that for
  noting, add `"Bash(bycatch add *)"` to `permissions.allow` in `~/.claude/settings.json`.
- **A new version** comes with `claude plugin marketplace update bycatch`, then
  `claude plugin update bycatch@bycatch`. To get it by itself, type `/plugin`, open **Marketplaces**, choose
  `bycatch` and turn auto-update on.
- **To take it out:** `claude plugin uninstall bycatch@bycatch`. Your notes stay.

If a repository has the hooks of `bycatch init` as well, each hook runs twice. Use one of the two there.

### The net beside the chat

With the plugin, Claude Code shows what your sessions caught, in the terminal, the desktop app and VS Code. Above
the prompt stands one line, such as `◆ 2 in the net · 1 waits for you`. **Go through them** beside it
asks Claude to bring up what waits, a few at a time, here in the chat.

If you would rather look and press, type `/net`: a panel beside the chat shows the net and your notes. It never opens by
itself. One note is open, with its reason and its buttons; press another to open that one.

| Button | What it does |
| --- | --- |
| **Yes**, **No** | answers what Claude prepared, as `bycatch sort ID --yes` or `--no` does |
| **Send home** | sends the note to its home. Where only Claude can write, as in Linear, Claude gets a message to do it |
| **Do now** | asks Claude to do it now |
| **Drop** | takes it out. **Undo** brings it back |

A question has a field for your answer. Nothing is sent or dropped until you press, and Claude hears with your next
message what you settled.

When the net is empty, the line is gone. **Hide the
net** at the bottom of the panel, or `/net off`, hides both in all your projects, and `/net` brings them back.

**In Codex, and wherever Claude Code cannot draw,** there is no panel. You get the same through the chat: the agent
puts to you what needs your word, by number and title, and does what you answer. Ask "what waits for me?" to see it all.

## The plugin for Codex

From the release after v0.5.1 on. In a terminal:

```sh
codex plugin marketplace add ostrenkiy/homebrew-tap
codex plugin add bycatch@bycatch
```

1. **Trust its hooks.** Codex leaves that step to you. In a terminal it asks "Hooks need review" at the next start: choose
   "Trust all and continue". In the app, trust them where it lists the hooks. Nothing of Bycatch runs before that.
2. **Say yes to the setup.** The plugin is small and does not hold the program. If Bycatch is not on this computer, your
   agent says so in the next session and offers to fetch it. It asks you one question, where tasks and ideas should go.

After that, a session notes what it leaves behind and asks you once, as in Claude Code.

- **You have Bycatch already?** The plugin uses it. `bycatch setup` sees the plugin and leaves hooks and skill to it, so
  nothing runs twice.
- **Updates.** The program is updated as before, and the plugin needs nothing for that. When the plugin itself changes,
  which is rare, get it with `codex plugin marketplace upgrade`. Codex then asks you to trust the hooks once more.
- **Take it out:** `codex plugin remove bycatch@bycatch`. The program stays; `bycatch setup --remove` takes that out.

## Without Homebrew or Scoop

Take the file for your computer from the [releases](https://github.com/ostrenkiy/homebrew-tap/releases),
or from the person who told you about Bycatch. It brings an installer, which copies one file to
`~/.local/bin`, needs no administrator, and says what is left to do. To update, run the installer of a
newer file. To remove Bycatch, delete `~/.local/bin/bycatch`, on Windows `.local\bin\bycatch.exe` in your user
folder. Use one way only: with two, an old Bycatch can stand in front of the new one.

| Computer | File |
| --- | --- |
| Mac, any | `bycatch-VERSION-macos.zip` |
| Windows | `bycatch-VERSION-windows-amd64.zip` |
| Linux | `bycatch-VERSION-linux-amd64.tar.gz`, or `linux-arm64` for ARM |

**Mac.** Double-click the zip, unless your browser has unpacked it already. Open Terminal, type
`sh` and a space, drag the file `install.sh` from the unpacked folder into the window, and press
Return. Do not open `bycatch` itself with a double click: macOS refuses to start it, because Bycatch is not
signed with Apple yet. The installer takes the "downloaded" mark off the copy it installs, and says
so.

**Windows.** Unpack the zip, open PowerShell in the unpacked folder and run:

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1
```

**Linux.** In the folder with the file, with the version it has:

```sh
tar xzf bycatch-VERSION-linux-amd64.tar.gz && sh bycatch-VERSION-linux-amd64/install.sh
```

## If you are an agent

- **Run each command by itself**, not joined with others by `;` or `&&`. An approval holds for one command.
- **Run them outside your sandbox**, and ask for approval where you have to: `brew` and `scoop` need the
  network, and `bycatch` needs its inbox, which lies outside the project. If a command cannot reach the network
  or is denied access, that is the reason. Do not look for a way around it. If nobody can approve, stop
  and say which commands are left.
- **Install Bycatch once.** If `bycatch version` answers already, compare it with the newest version among the
  [releases](https://github.com/ostrenkiy/homebrew-tap/releases). If it is older, or no version number,
  tell the person and offer to [update](#update) it.
- **Without Homebrew or Scoop** do not install one unasked: use the [file](#without-homebrew-or-scoop).
- **Where things go is the person's choice.** Run `bycatch init`, show them its advice and ask. If they are
  not there, leave it open: items wait in the inbox until somebody chooses. If they told you already,
  pass it on, such as `bycatch init --tasks files --decisions files`.
- **`bycatch init` lets the everyday commands of Bycatch run without a prompt**, in this project only, and
  says so. Sending an item home with `bycatch sort` is not among them, on purpose: it can put text where
  others read it. Do not offer to allow it; the person can ask for that. If they want no command to run without a prompt, use `bycatch
  init --no-allow`.
- **Leave to the person** what only they can do: restart Claude Code or Codex, trust the folder, and in
  Codex trust the hooks of Bycatch under `/hooks`. Until then a session shows no list. Commit the files if
  they want you to commit.

## Tell us

We want to know what confused you, what you had to look up, and whether the list at the start of a
session was worth having. Start a
[discussion](https://github.com/ostrenkiy/bycatch/discussions/new/choose), or write to the person who gave you
Bycatch. For a problem, add what `bycatch version` prints, your system, and the command with its output.
Discussions are public, so take out anything private first.
