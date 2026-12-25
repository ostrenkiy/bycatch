# Getting started with Bycatch

A coding agent notices things it does not finish: a flaky test, a decision made along the way, an
idea, a question for you. The session ends, and they are gone. Bycatch is an inbox for them. The agent
notes each one, is asked at the end of its turn to sort what it noted, and the next session starts
with a list of what is still open. Sorted items go to the tools your project already uses.

You need Git, and [Claude Code](https://code.claude.com/docs/en/setup) or
[Codex](https://learn.chatgpt.com/docs/codex/cli). On Windows you also need
[Git for Windows](https://git-scm.com/downloads/win).

You can also let your agent do all of this. Tell Claude Code or Codex:

> Install Bycatch and set it up on this computer. The guide is at
> https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md

Agents: read [this part](#if-you-are-an-agent) first.

## 1. Set up your computer

**Mac and Linux:**

```sh
curl -fsSL https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.sh | sh
```

**Windows**, in PowerShell:

```powershell
irm https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.ps1 | iex
```

It downloads one program, checks it, and puts it into `~/.local/bin`, on Windows `.local\bin` in your user folder. No
administrator is needed. Then it says what it will change and asks one question:

```
One question: where should tasks and ideas go once they are sorted?
  1  ask me in each project, when the first one comes up (press Enter)
  2  GitHub Issues, each project in its own
  3  files in the repository, each project in its own
  or type the tool you use, such as "Linear, team Web"
```

None of your settings is changed before you answer. At the end it lists every file it wrote and what is left to do: restart Claude
Code and Codex, and in Codex type `/hooks` and trust those of Bycatch, because Codex does not run them before that.

**From then on every Git repository on this computer has an inbox of its own,** and none of them gets a file. A second
project needs nothing. What you noted in one project is not shown in another.

- **To change the answer,** run `bycatch setup` again, or say it at once: `bycatch setup --tasks "Linear, team Web"
  --decisions files`.
- **Tasks and ideas wait for your yes** before they leave the computer. `bycatch setup --ask-first none` ends that.
- **With Homebrew or Scoop:** see [below](#with-homebrew-or-scoop). The rest is the same.

Your tool can be any that your agent reaches: Linear, Jira, GitLab, Notion, Confluence. Bycatch tells the agent what to
put there, and the agent uses the connection it has. For GitHub Issues Bycatch uses [`gh`](https://cli.github.com),
signed in as you, and only in repositories that you may change.

## 2. When one repository is different

You can skip this.

- **Other homes for one project,** kept on your computer: `bycatch setup --here --tasks files` in it.
- **The same for a whole team:** run `bycatch init` at its top, choose, and commit the files. They count there for
  everybody who has Bycatch, before the settings of each computer. For people who do not have it, they do nothing.
- **A second copy of a repository** with the same address is asked about once, because an archive from somebody else can
  carry your address. `bycatch setup --here` lets it use the same inbox, and with `--apart` it gets one of its own. A
  worktree needs neither.

## 3. Your first session

**Claude Code.** Start it in the repository and accept the question whether you trust the folder.

**Codex.** Start it in the repository, trust the project, and trust the entries of Bycatch under `/hooks`, if you
have not yet.

Then try:

> Look through this project for one thing worth fixing later. Note it with Bycatch, and do not fix it.

- The agent runs `bycatch add` with a title and a reason.
- When its turn ends, it is asked once to sort what it noted.
- It does the item, sends it to the place you chose, or drops it. You are asked before `bycatch sort` runs,
  because that can put text where others read it. Codex may first say that the command was refused:
  its sandbox does not let it reach the inbox. Allow it to run outside the sandbox.
- Whatever stays unsorted is on the list that your next session starts with.

**Before a task or an idea leaves the computer, your agent asks you.** It prepares them, lists them in its reply, and
files what you say yes to. You can answer for several at once: "yes to 1 and 2, no to 3".

After that there is nothing to remember: work as usual. To look yourself, run `bycatch sort` for the list
with its reasons.

## What leaves your computer

Bycatch has no account, no server of its own and no usage statistics, and it makes no calls to a model.
The inbox is a file on your computer. An item leaves it only when it is sorted into a place you
chose, such as a GitHub issue. Only if you set up a server of your
own does the inbox lie there instead, together with what a note keeps of the
[moment it was noted](shared-inbox.md#before-you-start-who-can-read-what). As with everything an agent reads, the items it works with are
part of its conversation with Claude or Codex.

## Update

1. Close Claude Code and Codex, then copy your inboxes to a safe place. A newer Bycatch can change how
   the inbox is stored, as v0.2.0 and v0.4.0 do, and an older one cannot open it after that. Update Bycatch on
   every computer where you work on the same repository.

   ```sh
   # macOS
   cp -R ~/Library/Application\ Support/bycatch ~/bycatch-backup-$(date +%Y-%m-%d-%H%M)
   # Linux
   cp -R ~/.local/share/bycatch ~/bycatch-backup-$(date +%Y-%m-%d-%H%M)
   ```

   ```powershell
   Copy-Item -Recurse "$env:USERPROFILE\.local\share\bycatch" "$env:USERPROFILE\bycatch-backup-$(Get-Date -Format yyyy-MM-dd-HHmm)"
   ```

2. Run the line from [step 1](#1-set-up-your-computer) again. With Homebrew it is `brew upgrade bycatch`, with Scoop
   `scoop update` and then `scoop update bycatch`. Your inbox and your choices stay. The release notes say what is new.

To go back, install the older version from its [file](#from-a-file) and put the copy in
the place of the folder it came from. What was noted since then is lost.

## If you had tq

Bycatch was called `tq` up to v0.4.0. It finds what tq left, so nothing is lost and there is no hurry:

- **Your notes** stay in the folder `tq` where they are, and Bycatch goes on using it. To give the folder the
  new name, close Claude Code and Codex and rename it from `tq` to `bycatch`. [Take it out](#take-it-out)
  says where it lies.
- **The variables** that begin with `TQ_` still count where the one that begins with `BYCATCH_` is not set.

What you do, once:

1. On each computer, copy your inboxes as under [Update](#update), with `tq` in place of `bycatch` in the
   first path. [Set up your computer](#1-set-up-your-computer), then run `brew uninstall tq` or `scoop uninstall tq`.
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

1. Run `bycatch setup --remove`. It takes out what the setup wrote, to the letter, and the program too if the line from
   step 1 installed it. Otherwise it names the command: `brew uninstall bycatch` or `scoop uninstall bycatch`.
2. In a repository that has files of Bycatch, do this before: run `bycatch sort` and deal with what is still there, then
   `bycatch init --remove`, delete `.bycatch.rules.toml`, and commit.
3. Your inboxes stay until you delete them: `~/Library/Application Support/bycatch` on macOS,
   `~/.local/share/bycatch` on Linux, and `.local\share\bycatch` in your user folder on Windows. The folder is
   called `tq` there if you used Bycatch under that name.

## When something is off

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

Start Claude Code, or type `/reload-plugins` if it is running. Then type `/bycatch:setup`: Claude asks you once where
things should go and sets up the computer, as in [step 1](#1-set-up-your-computer). Until then the plugin does nothing.

- **The program is there for Claude, not in your own terminal.** For that, and for Codex, install Bycatch as in
  [step 1](#1-set-up-your-computer). Both can be there; keep them at the same version.
- **A new version** comes with `claude plugin marketplace update bycatch`, then
  `claude plugin update bycatch@bycatch`. To get it by itself, type `/plugin`, open **Marketplaces**, choose
  `bycatch` and turn auto-update on.
- **To take it out:** let Claude run `bycatch setup --remove`, then `claude plugin uninstall bycatch@bycatch`. Your notes stay.

If a repository or your own settings have the hooks of Bycatch as well, nothing happens twice: the first hook of
a moment acts, and the others stay silent.

## With Homebrew or Scoop

**Mac and Linux**, with [Homebrew](https://brew.sh):

```sh
brew install ostrenkiy/tap/bycatch
```

**Windows**, with [Scoop](https://scoop.sh):

```powershell
scoop bucket add bycatch https://github.com/ostrenkiy/homebrew-tap
scoop install bycatch/bycatch
```

Then open a new terminal and run `bycatch setup`. Homebrew can print a lot. It may update itself and other packages
first, clean up old copies, and warn at length about untrusted taps. None of that is about Bycatch.

If you had Bycatch before, installed in another way, delete that one first: it can hide the new one.

## From a file

Take the file for your computer from the [releases](https://github.com/ostrenkiy/homebrew-tap/releases),
or from the person who told you about Bycatch. It brings an installer, which copies one file to
`~/.local/bin`, needs no administrator, and says what is left to do. To update, run the installer of a
newer file. Then run `bycatch setup` in a new terminal. Use one way only: with two, an old Bycatch can stand in front of the new one.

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
  tell the person and offer to [update](#update) it, the copy of the inboxes first.
- **Install with the line of step 1.** It asks nothing where no person is at the terminal, and ends with what to ask.
  If the person uses Homebrew or Scoop, use that instead, then run `bycatch setup`.
- **Where things go is the person's choice.** Ask them that one question, then run `bycatch setup --tasks HOME`. If they
  are not there, leave it open: items wait in the inbox until somebody chooses.
- **The setup writes into the person's own settings,** and lets the everyday commands of Bycatch run without a prompt.
  Tell them so. Sending an item somewhere is not among them, on purpose: it can put text where others read it. Do not
  offer to allow it. If they want no command to run without a prompt, use `bycatch setup --no-allow`.
- **Do not run `bycatch init`** unless they want files for a team in the repository.
- **Leave to the person** what only they can do: restart Claude Code or Codex, trust the folder, and in
  Codex trust the hooks of Bycatch under `/hooks`. Until then a session shows no list.

## Tell us

We want to know what confused you, what you had to look up, and whether the list at the start of a
session was worth having. Write to the person who gave you Bycatch. For a problem, add what `bycatch version`
prints, your system, and the command with its output. Take out anything private first.
