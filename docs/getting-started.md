# Getting started with tq

A coding agent notices things it does not finish: a flaky test, a decision made along the way, an
idea, a question for you. The session ends, and they are gone. tq is an inbox for them. The agent
notes each one, is asked at the end of its turn to sort what it noted, and the next session starts
with a list of what is still open. Sorted items go to the tools your project already uses.

You need a Git repository, and [Claude Code](https://code.claude.com/docs/en/setup) or
[Codex](https://learn.chatgpt.com/docs/codex/cli). On Windows you also need
[Git for Windows](https://git-scm.com/downloads/win).

The quickest way is to let your agent do it. In a repository of yours, tell Claude Code or Codex:

> Install tq and set it up for this project. The guide is at
> https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md

Agents: read [this part](#if-you-are-an-agent) first.

## 1. Install tq

**Mac and Linux**, with [Homebrew](https://brew.sh):

```sh
brew install ostrenkiy/tap/tq
```

**Windows**, with [Scoop](https://scoop.sh):

```powershell
scoop bucket add tq https://github.com/ostrenkiy/homebrew-tap
scoop install tq/tq
```

If you use neither, there is [another way](#without-homebrew-or-scoop) at the end. If you had tq before,
installed in another way, delete that one first: it can hide the new one.

Homebrew can print a lot here. It may update itself and other packages first, clean up old copies, and
warn at length about untrusted taps. None of that is about tq, and the installation goes on.

Open a new terminal and check it:

```sh
tq version
```

## 2. Set up a repository

At the top of a repository of yours:

```sh
tq init
```

It adds a few files: `.tq.toml` and `.tq.rules.toml`, the hooks and a skill for Claude Code and
Codex, and a short block in `AGENTS.md`. Then it looks at what your project uses and advises where
each kind of item could go. You choose. Some examples:

| Your project | A choice that fits |
| --- | --- |
| Tasks in Linear, notes in the repository | `tq init --tasks "Linear, team Web" --decisions files` |
| Hosted on GitLab, issues there | `tq init --tasks "GitLab issues" --decisions files` |
| Hosted on GitHub, issues there | `tq init --tasks github --decisions files` |
| Notes and tasks in Notion | `tq init --tasks "Notion, page Backlog" --decisions "Notion, page Decisions"` |
| No tracker, a project of your own | `tq init --tasks files --decisions files` |

For GitHub Issues tq uses [`gh`](https://cli.github.com), signed in as you. Files it writes itself.
For any other tool it tells the agent what to put there, and the agent uses the connection it has to
that tool. If the agent has none, choose files for now. You can also leave the choice open: the
agent asks you when it sorts the first item.

Commit the files. For people on your team who do not have tq, the hooks do nothing.

## 3. Your first session

**Claude Code.** Start it in the repository and accept the question whether you trust the folder.

**Codex.** Start it in the repository, trust the project, type `/hooks` and trust the entries of tq.
Codex does not run them before that.

Then try:

> Look through this project for one thing worth fixing later. Note it with tq, and do not fix it.

- The agent runs `tq add` with a title and a reason.
- When its turn ends, it is asked once to sort what it noted.
- It does the item, sends it to the place you chose, or drops it. You are asked before `tq sort` runs,
  because that can put text where others read it. Codex may first say that the command was refused:
  its sandbox does not let it reach the inbox. Allow it to run outside the sandbox.
- Whatever stays unsorted is on the list that your next session starts with.

**Your agent files leftovers by itself and tells you.** To be asked first, run
`tq init --ask-first task,idea`, or `all`. It then prepares them, lists them in its reply, and files what you
say yes to. You can answer for several at once: "yes to 1 and 2, no to 3".

After that there is nothing to remember: work as usual. To look yourself, run `tq sort` for the list
with its reasons.

## What leaves your computer

tq has no account, no server of its own and no usage statistics, and it makes no calls to a model.
The inbox is a file on your computer. An item leaves it only when it is sorted into a place you
chose, such as a GitHub issue. Only if you set up [a server of your own](shared-inbox.md) does the
inbox lie there instead. As with everything an agent reads, the items it works with are part
of its conversation with Claude or Codex.

## Update

1. Close Claude Code and Codex, then copy your inboxes to a safe place. A newer tq can change how
   the inbox is stored, as v0.2.0 does, and an older one cannot open it after that. Update tq on
   every computer where you work on the same repository.

   ```sh
   # macOS
   cp -R ~/Library/Application\ Support/tq ~/tq-backup-$(date +%Y-%m-%d-%H%M)
   # Linux
   cp -R ~/.local/share/tq ~/tq-backup-$(date +%Y-%m-%d-%H%M)
   ```

   ```powershell
   Copy-Item -Recurse "$env:USERPROFILE\.local\share\tq" "$env:USERPROFILE\tq-backup-$(Get-Date -Format yyyy-MM-dd-HHmm)"
   ```

2. Run `brew upgrade tq`, or on Windows `scoop update` and then `scoop update tq`. Your inbox and your
   choices stay. The release notes say what is new.

To go back, install the older version from its [file](#without-homebrew-or-scoop) and put the copy in
the place of the folder it came from. What was noted since then is lost.

## Take it out

1. In the repository run `tq sort` and deal with what is still there. Then run `tq init --remove`,
   delete `.tq.rules.toml`, and commit.
2. Run `brew uninstall tq`, or `scoop uninstall tq`.
3. Your inboxes stay until you delete them: `~/Library/Application Support/tq` on macOS,
   `~/.local/share/tq` on Linux, and `.local\share\tq` in your user folder on Windows.

## When something is off

- **`tq` is not found.** Open a new terminal. If that does not help, look at what the installation said
  in its last lines.
- **`tq version` shows an old version.** Another tq stands in front of the new one. `which -a tq`, or
  `where.exe tq` on Windows, lists them all. Delete the one that did not come from Homebrew or Scoop,
  often `~/.local/bin/tq`, and open a new terminal.
- **A new session shows no list.** Restart Claude Code or Codex after installing tq, and check that you
  trusted the folder, and in Codex the entries under `/hooks`. With an empty inbox the list is a single line.
- **Windows blocks the program.** Smart App Control blocks programs that are not signed. Do not turn
  it off for tq; tell us instead.

## Without Homebrew or Scoop

Take the file for your computer from the [releases](https://github.com/ostrenkiy/homebrew-tap/releases),
or from the person who told you about tq. It brings an installer, which copies one file to
`~/.local/bin`, needs no administrator, and says what is left to do. To update, run the installer of a
newer file. To remove tq, delete `~/.local/bin/tq`, on Windows `.local\bin\tq.exe` in your user
folder. Use one way only: with two, an old tq can stand in front of the new one.

| Computer | File |
| --- | --- |
| Mac, any | `tq-VERSION-macos.zip` |
| Windows | `tq-VERSION-windows-amd64.zip` |
| Linux | `tq-VERSION-linux-amd64.tar.gz`, or `linux-arm64` for ARM |

**Mac.** Double-click the zip, unless your browser has unpacked it already. Open Terminal, type
`sh` and a space, drag the file `install.sh` from the unpacked folder into the window, and press
Return. Do not open `tq` itself with a double click: macOS refuses to start it, because tq is not
signed with Apple yet. The installer takes the "downloaded" mark off the copy it installs, and says
so.

**Windows.** Unpack the zip, open PowerShell in the unpacked folder and run:

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1
```

**Linux.** In the folder with the file, with the version it has:

```sh
tar xzf tq-VERSION-linux-amd64.tar.gz && sh tq-VERSION-linux-amd64/install.sh
```

## If you are an agent

- **Run each command by itself**, not joined with others by `;` or `&&`. An approval holds for one command.
- **Run them outside your sandbox**, and ask for approval where you have to: `brew` and `scoop` need the
  network, and `tq` needs its inbox, which lies outside the project. If a command cannot reach the network
  or is denied access, that is the reason. Do not look for a way around it. If nobody can approve, stop
  and say which commands are left.
- **Install tq once.** If `tq version` answers already, compare it with the newest version among the
  [releases](https://github.com/ostrenkiy/homebrew-tap/releases). If it is older, or no version number,
  tell the person and offer to [update](#update) it, the copy of the inboxes first.
- **Without Homebrew or Scoop** do not install one unasked: use the [file](#without-homebrew-or-scoop).
- **Where things go is the person's choice.** Run `tq init`, show them its advice and ask. If they are
  not there, leave it open: items wait in the inbox until somebody chooses. If they told you already,
  pass it on, such as `tq init --tasks files --decisions files`.
- **`tq init` lets the everyday commands of tq run without a prompt**, in this project only, and says so.
  `tq sort` is not among them, on purpose: it can put text where others read it. Do not offer to allow
  it; the person can ask for that. If they want no command to run without a prompt, use
  `tq init --no-allow`.
- **Leave to the person** what only they can do: restart Claude Code or Codex, trust the folder, and in
  Codex trust the hooks of tq under `/hooks`. Until then a session shows no list. Commit the files if
  they want you to commit.

## Tell us

We want to know what confused you, what you had to look up, and whether the list at the start of a
session was worth having. Write to the person who gave you tq. For a problem, add what `tq version`
prints, your system, and the command with its output. Take out anything private first.
