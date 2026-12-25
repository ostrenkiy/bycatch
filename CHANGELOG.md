# Changelog

What changed for people who use Bycatch, newest first. Up to v0.4.0 it was called `tq`. A release takes
its notes from here: the section has to be there before the version is tagged.

## Unreleased

**The old task tracker is gone.** Before Bycatch was an inbox, it was a task tracker of its own, with commands such as
`claim`, `ready` and `done`. If your repository has the file `.bycatch.rules.toml`, you have the inbox already, and nothing changes.
If you still have tasks in the tracker, none is lost: your agent says once how many are left, and `bycatch export` writes all of them out, so
that it can put what still matters where your tasks live now. `bycatch init` then gives the repository the inbox.

- A server always shares its inboxes. `--inbox` and `--allow-query` are no longer needed, and do no harm.
- Allow rules for the old commands are taken out of a repository the next time `bycatch init` runs there.
- "Take back 1" from a clean-up now works in a new chat too: `bycatch groom --last` shows the last clean-up and how to
  undo each change of it, and the inbox points there for two weeks.
- A note you asked for is not called "done" only because it was written down. Agents that work without the Bycatch skill did that.
- When Bycatch does not know a repository, its messages say "inbox" where they said "backlog".

- A server of your own refuses an address that sends more than 6,000 requests or 30 wrong keys in ten minutes. A note
  that is refused waits on the computer and is sent later.
**One line sets up a whole computer.** It installs Bycatch, asks where tasks should go, and from then on every Git
repository on the computer has an inbox. No file is added to any repository. The
[guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#1-set-up-your-computer) has the line for macOS and Linux and the one for Windows. If you
have Bycatch already, update it and run `bycatch setup`.

**Your agent now makes GitHub issues, as it does in Linear and Jira.** Bycatch no longer calls GitHub itself. If your tasks go to
GitHub, nothing in your files has to change, but Claude Code or Codex may ask before it writes there, and `bycatch health
--online` is gone: ask your agent for the check, and it brings the open issues. The
[guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#if-bycatch-made-your-github-issues-until-now) says what else is different.

**A long backlog is offered a clean-up on the first day, in any tool.** Until now that worked for lists in files only. If your
tasks are in GitHub, Linear or another tool, your agent counts the open ones once, and with 20 or more it offers to clean
up. Say no, and it does not ask again before 20 new entries. Not in Claude's cloud sessions.

- **"What did I catch this week?" also says what was cleaned up,** such as 40 items before and 23 after. It knows the clean-ups
  that were carried out from the same computer.
- **`bycatch health` starts with a sentence** such as "Of 61 open items, 24 were not touched for 30 days", and the score comes
  last. A good clean-up can lower the score, because it counts shares. `--json` is as before.
- Repositories that were set up with `bycatch init` keep their files and their choices. Nothing in them has to change.
- `bycatch setup --remove` takes everything out again, and the program too if the installer put it there. Notes stay.
- If your inbox is on a server or in an account, each repository still needs your yes once on each computer. Your agent
  asks. Until then its notes wait on the computer, and it shows nothing from the server. After this update that goes for
  repositories you already use as well, once.
- `bycatch setup --here --remove` takes one repository off its inbox, and it stays off until you say otherwise.
- **Ask your agent "Is Bycatch working?"** The new `bycatch check` looks at the program, Claude Code and Codex, the
  inbox or your server, and each place your items go to. The first line is the answer, every problem has one next
  step, and it says what it can't see. `bycatch check --report` prints a text for a bug report with nothing private in it.
- `bycatch setup --here --tasks HOME` gives one project another home, kept on your computer.
- **Choose the homes in the chat, and see that each one works.** Ask your agent where your notes should go. It says in one
  message which tools it found and what it would put where. Answer in your own words, such as "yes, but ideas to Notion".
  Then it sends one test note to each home, reads it back, deletes it, and tells you which site it reached. Without an
  agent, `bycatch homes` and `bycatch homes --test` do the same for files.
- With this setup, tasks and ideas wait for your yes before they leave the computer. `--ask-first none` ends that.
- When your agent advises to drop a note and you say "yes", the note is dropped. Its instructions could be read so that
  it filed the note instead.
- Tasks and ideas you said yes to no longer begin with your agent's advice, such as "Keep: ".
- Hooks no longer run twice where the plugin, a repository and your own settings all have them.
- For Claude's cloud: name each repository with its project in the line `trust=` of the setup script, such as
  `github.com/you/site=site-300e`. A changed project file then opens no other project.
- `/bycatch:setup` of the Claude Code plugin sets up the computer too, and asks one question.
- `bycatch sort --show B-1 B-2 B-3` shows several notes in full at once. Agents wrote a loop for this, which Claude Code refuses.
- **Entries that your agent makes in a tool look alike.** Bycatch now tells it how to mark an idea, where the owner
  goes, and how to add to an entry that is there already without replacing its text. What you say about the place
  in `.bycatch.rules.toml` still comes first. An agent that made an entry without reading this is told once, before
  the address is recorded.
- **Reviewers can see what a change left behind.** With `left_behind = "repository"` under `[links]` in `.bycatch.rules.toml`, your
  agent writes one short comment on its pull or merge request: what it noticed on the way and did not do, with links. It
  keeps that one comment up to date and writes none when there is nothing. Only entries that every reader of the code
  can open are named, never what is still in your inbox. It is off until a project adds the line; run `bycatch init`
  after that, and update Bycatch on every computer first.
- **A decision keeps the day it was made.** When a note names an earlier day, such as "decided on 22 December", your
  agent is asked which day goes into the decision, in place of today's going in silently.
- A server of your own can wait for your yes before it installs a new version: `bycatch-update --install --approve`,
  and then `bycatch-update --to VERSION SHA256` for exactly the download that you looked at.
- A server that updates itself notes every update that fails in the project of `--report-to`; before, only the first note
  arrived. For that, install the new `server-update.sh` once: a server does not renew it by itself.
- **The night shift does small things while you sleep.** Tell your agent "do 3 and 5 tonight", and in the morning one
  message says which drafts wait for you and what did not work. It is off until you switch it on
  (`bycatch night --on`), takes only what you let it have, at most three items a night, and is told never to merge.
- **You settle your notes in the chat, in your own words.** Your agent now brings up at most three at a time, numbered,
  each with what it would do and why. Answer "yes to 1 and 3, drop 2", or anything else, and it does that. When
  something waits for you, a session offers once a day to go through it.
- **The end of a turn no longer looks like an error in Claude Code.** Where the terminal showed "Stop hook reported a
  problem" and some twenty lines, you now see one line, such as `Bycatch: "Fix the login test" has no home yet`. It
  needs Claude Code 2.1.163 or later. Run `bycatch init` once in each repository to give the skill the same words.
- An agent that you told to change nothing no longer notes anything by itself. It tells you what it would note. A limit on
  the work, such as "nothing else" or "don't fix it", keeps no note back.
- A question that the reply has put to you already is not brought up a second time.
- **`bycatch health` no longer calls a short, clear task vague.** "Order mails end up in spam" says what is wrong, also without a
  text beside it; "Fix the thing with the footer" does not. Scores change with it, so the rules have a new name, `health-4`.
- A list that PowerShell on Windows wrote with `>` is read by `bycatch groom` and `bycatch health --from`. Before, they refused its
  form.
- `bycatch health` reads what stands behind the owner of a task in a file, such as "Owner: ana. The link is dead." Before, it
  called such a task a title and nothing else.
- **What did you mention last month and never do?** `bycatch lookback` lists the projects that you talked about with
  Claude Code or Codex on this computer, and about how many tokens it takes to read each. Choose one, and your agent
  reads those conversations and shows you at most ten things that were left lying. You keep or drop each one,
  and what you keep is noted with its old date and conversation.
  Bycatch sends nothing, and leaves out what looks like a password or key.
- **The net beside the chat.** With the plugin, Claude Code shows one line above the prompt, such as `◆ 2 in the net · 1
  waits for you`, and "Go through them" brings those up in the chat. Who would rather look and press types `/net`: a
  panel shows the net and your notes, each with its buttons. `/net off` hides both. In Codex there is no panel; the same
  questions come in the chat, as before.
- **Cleaning up is one short message in the chat.** Ask your agent to clean up the backlog: you get how many items there
  are before and after, and at most seven numbered changes with the reason and what gets lost. Answer in your own
  words, such as "yes to all but 3" or "show 3". Only what got a yes happens, and "take back 2" undoes a change later.
- **The terminal shows you the net.** `bycatch sort` lists what waits for you first, then what was caught, in colour
  and on one screen. Agents, scripts and `--json` get the same plain text as before. `NO_COLOR=1` turns the colours off.
- **Ask your agent "what did I catch this week?"** and it says in three lines what was caught, what became of it, and what is
  still in the net, counted from the inbox. If you want something to show, it draws a picture of the net with a mesh
  filled for each catch: numbers only, no text of a note, and nothing is sent anywhere. You can do it yourself with
  `bycatch digest`, and with `--picture week.png`.
- **A note remembers where it came from.** `bycatch sort B-7` shows the branch, the files, and a few lines of the chat
  and the code from the moment it was noted, also when the conversation is long gone. The task or decision it
  becomes says the branch and the files in one line. What looks like a password or a key is left out. With a server of
  your own, the lines go there too. New projects have it. For others, add `origin = "lines"` under `[buffer]` in
  `.bycatch.rules.toml`, after Bycatch is updated on every computer; `origin = "facts"` leaves the lines out.
- **This version changes how the inbox is stored, and copies it by itself before.** You no longer copy anything by hand.
  Bycatch checks that the copy is whole and says where it is; the
  [guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#update) says how to go back. Update a server of your own first. Older versions go
  on working with a newer server.
- **An old note comes up when its file does.** When your agent changes a file that an older note is about, it gets that
  note with its reason. If it belongs to the work, the agent tells you in one sentence and asks. You see nothing
  otherwise, it happens at most once in a session, and nothing is done without your yes. New projects have it. For
  others, run `bycatch init` or `bycatch setup` again, and add `show_fitting = true` under `[buffer]` in the rules file after
  Bycatch is updated on every computer. **Codex asks you to trust one more hook:** type `/hooks` there after the update.
- **A note that Bycatch confirmed is on the disk,** also when the power fails a moment later.
- An inbox server that you update by hand no longer keeps its test copy running afterwards. If you did that with
  v0.4.0, moving the server to the new name could stop half way; the
  [guide](https://github.com/ostrenkiy/bycatch/blob/main/docs/shared-inbox.md#a-server-that-still-runs-tq) now ends that process first and says how to go back.
- **Fewer prompts after `bycatch init`.** Sorting a note, dropping it or preparing it for your yes no longer asks for
  permission in Claude Code and Codex, as after `bycatch setup`. Sending one home still asks. Run `bycatch init` again to get this.
- Fewer questions on Windows: Claude Code prefers PowerShell there, where each `bycatch` command asks. The start of a session now
  tells the agent to use Bash if it is there.
- **The last message has the answer in it.** When the end of a turn made the agent sort a note, its last message was often
  one short sentence, and the answer stood one message further up. Now it begins with the answer, in short. After "Is
  Bycatch working?" there is no question at all.
- `bycatch show B-1 B-2` shows notes in full, as `bycatch sort` does. An agent can use it without asking you.
- **An answer finds the session that asked.** With one inbox on a server, answer a question on any computer. The
  session that asked it hears your answer at the end of its next turn. Before, only the next session did.

## v0.5.1 (2026-12-25)

**If you use one inbox on a server, each repository needs your yes once on each computer.** Run
`bycatch setup --here` in it, or let your agent do it after you agreed. Until then a session says so in one line,
and new notes wait on the computer and go in with your yes. If you use Claude's cloud, name your repositories in the
new line `trust=` of the
[setup script](https://github.com/ostrenkiy/bycatch/blob/main/deploy/claude-cloud-setup.sh), or cloud sessions get
no inbox. The [guide](https://github.com/ostrenkiy/bycatch/blob/main/docs/shared-inbox.md#say-yes-to-your-repositories)
has the steps. The server needs no change, and nothing changes for an inbox on one computer.

- **Claude Code gets Bycatch with one line, the program included:**
  `claude plugin install bycatch --marketplace ostrenkiy/homebrew-tap`. Then type `/bycatch:setup` in a repository.
  It needs neither Homebrew nor Scoop, and on Windows its hooks need no Git Bash. The
  [guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#the-plugin-for-claude-code) says what it does not do.
- **Tasks in Notion are no longer called a poor fit.** `bycatch init` now treats a Notion database with a status like
  a tracker, for tasks and ideas. Name it in words: `bycatch init --tasks "Notion, the Tasks database"`.
- If your agent records an entry only by its number, such as `BYC-3`, Bycatch asks for the web address. Before, it
  said that there was no such file.
- Where your agent makes the entries itself, it now reads beforehand that recording one needs an owner, and for
  tasks how to tell that it is done. That saves it a second attempt.

## v0.5.0 (2026-12-25)

**tq is now called Bycatch**, and what you type is `bycatch`. Your notes and choices stay. It is a new program
beside the old one, so `brew upgrade` does not bring it. The
[guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#if-you-had-tq) has the steps; in short:

1. Install Bycatch on each computer and uninstall tq.
2. Run `bycatch init` in each repository and commit what it changes. Everybody who works on that repository
   needs Bycatch from then on.
3. In Codex, trust the hooks again under `/hooks`.

The inbox is stored as in v0.4.0. A server of your own goes on working with both. It gets new versions again after
[one move by hand](https://github.com/ostrenkiy/bycatch/blob/main/docs/shared-inbox.md#a-server-that-still-runs-tq). Variables that begin with `TQ_` still count.

What else is new:

- **An idea that your agent only mentions no longer gets lost.** Once in a session, and again after four hours,
  Bycatch asks the agent what it told you and did not note. Such ideas then wait for your yes or no, with the
  agent's advice, "keep" or "leave out". New projects have it. For others, add `ask_told = true` under `[buffer]` in
  `.bycatch.rules.toml`, after Bycatch is updated on every computer: an older one refuses a file with this line.
- A server that updates itself no longer writes into the inbox with the rights of root when it takes a version back.
  It gets this with the update; nothing is to be done. On a server, a project can no longer be called `update-asked`.
- "What now?" gets better answers: your agent looks at a task before it suggests it, adds what waits for you in
  other conversations, and says how many tasks are put off.

## v0.4.0 (2026-12-25)

**Copy your inbox before you update.** This version changes how the inbox is stored, and an older tq cannot
open it afterwards. The [guide](docs/getting-started.md#update) says how.

**The order, if you use tq on more than one computer:**

1. If you have a server of your own, copy its inbox and update the server first.
2. Then update tq on every computer, and where a cloud session installs it.
3. Only then use the new settings in `.tq.rules.toml`: `ask_first`, `waits_label`, `every` and `offer_after`. An
   older tq refuses a file with one of them, and sorting stops there.

What is new:

- **Your agent can ask before it files something.** `tq init --ask-first task,idea` switches it on, `all` for
  every kind. The agent prepares the items, you say yes or no to one or to all of them, and what waits for
  you no longer looks unsorted. `tq sort ID --ask` does it for a single item.
- **Ask "what now?"** and your agent runs `tq prime --overview`: what waits for you, what you marked as next in
  your tracker, and how much is in progress. If nothing is marked, it suggests one task and says why. It reads
  Markdown files and GitHub Issues; for another tool your agent brings the list. On GitHub, next is the status
  `Todo`. To list issues with a label as waiting for you, add `waits_label = "needs-decision"` to the kind in
  `.tq.rules.toml`.
- **Say "groom this project every week"**, and your agent prepares a clean-up while you do something else. It
  leaves a question in the inbox and changes nothing without your yes. `tq groom --every 14d` or `off` changes
  it.
- **The brief offers a grooming**, once a day, after 20 items went home from your computer. `tq groom --later`
  puts it off. New projects have it; for others, add `offer_after = 20` under `[groom]` to `.tq.rules.toml`.
- **You can groom a part**, such as `tq groom --list --only task`, and the count says what was left out. An
  item that stays can have its title, text, type or status put right.
- **A server of your own can update itself.** It copies the inbox, checks the download, tries the new version
  on a copy, and goes back when it fails. The program for it, `server-update.sh`, is in the download for
  Linux; its first lines say how to switch it on.

## v0.3.0 (2026-12-25)

The inbox is stored as in v0.2.0. If you come from v0.1.0, copy your inbox before you update; the
[guide](docs/getting-started.md#update) says how.

- Two branches that each keep a decision now merge without a conflict: a kind can go to a folder, where
  every entry is a file of its own. New repositories that choose `files` get `docs/decisions/`,
  `docs/ideas/` and `docs/tasks/`. To switch an existing one, change `path = "docs/decisions.md"` to
  `path = "docs/decisions/"` in `.tq.rules.toml`; what is in the old file stays there. Update tq on every
  computer first: an older one refuses a file with such a path.
- Ask your agent to groom the backlog, a document or a topic: `tq groom` tells it how, and where your
  project keeps things. It brings you a few decisions and changes nothing before your yes. `tq groom --check`
  no longer reports a repository with `.tq.rules.toml` as clean.
- When an agent grooms, tq counts: `tq groom --list` and `--count` find every item that the agent forgot, and
  what went missing in the change.
- `tq health` checks the tasks where your project keeps them. A file or a folder of entries is read at once,
  GitHub Issues with `--online`, and a list from any other tool with `--from FILE`. It says so when a place
  holds no open item, and gives no score for what it did not read. **If your tasks are in a tracker, plain
  `tq health` now ends with an error and a hint** (exit 6); before, it gave 100 out of 100 there.
- Where the agent makes an entry itself, such as in Linear or Jira, it hears first what the entry has to
  contain. A project that is set up already gets this with the next `tq init`.
- `tq add --help` and `tq prime --help` describe the inbox. In a project that uses the task tracker they
  describe the tracker, as before.
- `tq hook ... --below` gives the brief and the question about leftovers to a session that starts in the
  folder above your repositories, as the threads of a Claude project do. It is meant for a cloud machine
  that holds only repositories you chose.

## v0.2.0 (2026-12-24)

**Copy your inbox before you update.** This version changes how the inbox is stored, and v0.1.0 cannot
open it afterwards. The [guide](docs/getting-started.md#update) says how.

- When Codex keeps a command of tq in its sandbox, the error says how to go on.
- The guide has a part for agents, so that Claude Code or Codex can install tq and set it up for you.
- The installer for Windows says what is left to do when it may not change the PATH.
- A small leftover becomes one quiet line under the larger item it belongs to: `tq sort ID --under PLACE`.
  `tq sort --dropped` lists what was dropped, for 14 days.
- An item and the change that settles it name each other: tq says how, such as `Closes #12`.
- Before a new entry the agent searches your tools for the same purpose, and `--part-of` links an entry
  with the larger one it belongs to.
- New repositories start with all three. An existing one goes on as before until you add `details = "quiet"`
  under `[weight]` and `changes = "item"` under `[links]` to `.tq.rules.toml` and run `tq init`. Update tq on
  every computer first: an older one refuses a file with these lines.
- Several computers can share one inbox on a server of your own. This is new and still being tried out, and
  nothing changes unless you set a server up.
- More characters that are drawn as nothing are shown as codes, so that a title cannot hide text.

## v0.1.0 (2026-12-24)

The first version meant for people other than its author.

- tq comes with Homebrew on macOS and Linux and with Scoop on Windows, or as a file with an installer.
  Go is no longer needed.
- Codex asks a session to sort what it noted at the end of a turn, as Claude Code does, and its hooks work
  on Windows. If you set up a repository before, run `tq init --remove` and `tq init` again.
- A guide for the first ten minutes: [getting started](docs/getting-started.md).
