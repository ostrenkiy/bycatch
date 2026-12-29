# Changelog

What changed for people who use Bycatch, newest first. Up to v0.4.0 it was called `tq`. A release takes
its notes from here: the section has to be there before the version is tagged.

## Unreleased

**In a project of Claude Code, questions reach you through the coordinator.** A thread that worked by itself put its open questions into the thread, where you might never look. Now it names them in one line each at the end of its report, and the coordinator asks you.
If you write in a thread yourself, it asks and answers you there. Every other chat stays as it was.

**A renamed repository counts once.** Claude in the cloud can have a repository twice, under its old and its new name. Bycatch then took it for two projects: the session saw how many notes wait, but not which, and could be
asked about the same note twice. Now it gets the whole list, once.

**Claude finds your notes by the address of the repository.** Asked with the address alone, the connector could say that Bycatch is not used in a repository that has its name in `.bycatch.toml`, and Claude left it at that. Now the answer says where to find the name.

**A short question gets one answer.** Asked "What comes first?", the agent could answer and then say the same again in other words, most of all in Codex. Now it answers once, and looks at the reasons behind your notes first. If you say more than a question, such as a wish or a decision, it still makes sure that this is noted.
Codex also hears not to join a command of Bycatch with another one, so its first one no longer fails in the sandbox.

**"Ask me first" decides about faults, wherever they are found.** An agent that found a clear fault during its work put it onto your task list, but one that saw it when it looked back at the end asked you. Now one setting decides.
If you want to be asked first, every such fault waits for you and you are reminded. If not, it goes onto the list and the agent tells you.

**You get the answer, not only the news that it is coming.** Now and then a chat in Claude Code ended on "I'm writing up the result now", and the result never came. Bycatch sees such an ending and has the agent write the answer.
It works for messages in English.

**You get one answer, and all of it.** An agent sometimes answered you, looked for things left behind, and then wrote a second, shorter message, and what you had asked for stood only in the first. In Claude Code the question now comes while the agent works,
so it notes what would be lost first and answers once. Where it did answer already, it sends all of it again.

**A colleague without Bycatch is left in peace.** In a repository that you set up with `bycatch init`, `AGENTS.md` told every agent to run `bycatch prime`, also on a computer where nobody has Bycatch. The agent tried it, and some told your colleague that the program is missing.
Now the section says that it does not apply there. Run `bycatch init` once more in such a repository and commit the change. `bycatch check` names the ones with the old text.

**Finished tasks leave the list.** An agent could read a task that was long done and leave it there. Now a session that will change something gets up to three old tasks to check before it begins, those closest to its work first. The next session gets others, so in time each task has its turn.
It closes one only if the project shows that it is finished, doubled or decided against, and tells you in one line.

**Every wish stands on your one task list.** If your tasks were files, Bycatch made a second folder for ideas, and a wish of yours could end up there, where nobody looks. Now whatever you ask for is a task, "some day" too, and goes onto your list without a second yes, unless you want to be asked first.
Ideas that nobody asked for stand on the same list and say so. If you keep ideas in a place of their own, name it with `bycatch init --home idea=PLACE`. A rules file that has the second folder already keeps it.

**A reminder says what it is about.** "Two notes wait for you" left you asking which ones. Now it names them.

**The last message is the answer, and one line.** Below what you asked for, an agent could add a line each on closed tasks, changed decisions, wishes, finds and notes. Now all of that has to fit into one line. Only a fault that hits somebody, or a question
that needs you, gets a line of its own.

**A clean-up that you passed over is not offered again.** Every month a chat could tell you once more that your list was never tidied, also after you had tidied it. Now an offer that you don't take is over. It comes back only when 20 new entries
have come in since. "Clean up" works at any time.

**What waits for you is offered once.** Every day a chat could tell you again that two notes wait for you, though you had gone on without a word. Now it says so once, and in a few words what they are about.
It comes back when something new waits, at most once a week, or after 30 days. "What waits for me?" works at any time.
What you put off with "later" is left out of it for 30 days.

**A fault is not forgotten.** When your agent finds a fault that hits somebody who uses your project, it still waits for your yes. If you don't answer, a later chat says it again in one line, by what goes wrong and for whom:
on another day, then after three days, then once a week. Your yes, your no or "later" ends that.

**`bycatch sort` takes several notes.** `bycatch sort B-1 B-2 --send --owner NAME` and the same with `--done`, `--drop`, `--ask`, `--undo` and `--kind` no longer end with an error. Each note gets its own line.

**Your agent looks at what was decided.** Bycatch put your decisions into the place you chose, and the next session was never told to look there, so it could propose what you had
turned down. Now each session hears at its start where decisions are kept and when to look, whether that is a folder, a file or a tool such as Notion. It hears nothing of it as long as a
folder or file has no decision yet. What you say now always goes before an older decision: your agent corrects the old one,
keeps its text below, and tells you.

**Days are the days of your calendar.** A task that you said yes to shortly after midnight could be filed under the day before, and west of Greenwich in the evening under the day after,
because Bycatch took the day of UTC there. Now a day in a file name, an entry or a message is the day on the computer you work at. Files that are there already keep their names.

**A clean-up is offered once.** With a long list your agent could tell you in chat after chat that you can say "clean up", until you said no. Now one chat says it, and then all of them keep
quiet about it for 30 days, on your other computers too. You can still say "clean up" at any time.

**You are asked once.** A question that waited for you could come up in chat after chat, even after you had said "do as you think best". Now your agent asks it again only if its work
depends on your answer. What you leave to it, it decides, tells you in one line and closes. It still asks about anything that can't be undone, costs money or reaches other people, and your
yes before a task or an idea leaves the computer stays as it was.

**Your list grows more slowly.** Bycatch asked your agent to note whatever was worth doing. Now it notes what you want for later, what you decide and what only you can
answer. What it finds itself becomes a note only if somebody who uses your project is hit: a wrong result, lost data, or someone who sees what they should not. A small fault
in a file that it changes anyway it repairs at once. Anything else it tells you once, and when in doubt it leaves the thing out.

**Choosing where notes go is one question.** "Where do your tasks and ideas live?" Your agent asks it when the first one comes up, and you name any tool in your own words, or files.
The advice of `bycatch init` and `bycatch homes`, and the test notes of `bycatch homes --test`, are gone. What you chose before stays.

**Old notes no longer come up at a file.** Your agent was handed an older note about the file it was changing.
It still sees older notes about the same file when it notes something, so that nothing is noted twice. `show_fitting` in a rules file does nothing now.
In Codex, trust the hooks of the plugin once more after the update, because one of them is described in new words.

**The weekly picture and summary are gone.** `bycatch digest` and `bycatch prime --caught` counted what was noted in a week and drew a picture of it. They changed nothing in a project.

**The panel beside the chat is gone.** The line above the prompt, such as `2 in the net`, stays, and so does **Go through them**, which leads into the chat.
`/net off` hides the line and `/net` brings it back. `bycatch sort --json` no longer has `goes_to`, which only the panel used.

**The night shift is gone.** `bycatch night` let your agent do small notes while you sleep. Claude and Codex run tasks on a schedule themselves, so Bycatch does one thing less.
Drafts that it left still stand with their notes. If your agent app runs `bycatch night --next` on a schedule, delete that schedule: the command now only says that it is gone.

**A finished task leaves the list.** If the code proves that a task is done, or the same task is there twice, your agent closes it without asking and tells you. Before, it only
made a note about it. The same goes for a task that you have decided against, or that your project's own documents rule out.
A task that is not committed to Git yet is only marked as closed and never deleted, so each one can come back. A clean-up of the whole list still waits for your yes.

**Your agent knows that the list should stay short.** At most six open tasks may be things that agents found. After that, your agent tells you about a new one at the top of its
message and doesn't file it. What you ask for is never counted. A question waits in the net only if work waits for your answer; any other one your agent asks once in the chat.

**The cloud plugin no longer makes Claude answer twice.** It asked Claude at the end of a turn to look back, and Claude then wrote its whole answer again. Now it says at the start of
a session what to do before the last message, and nothing at the end.

**"Note this for later" is answered once.** When you ask your agent to note a sentence of yours and it says that it did, Bycatch no longer asks about that note at the end of the
turn, so the answer does not come a second time. The next session sorts it.

**In Codex too, a question about your notes is answered once.** Bycatch did not recognize your message in the records that newer versions of Codex write, so there the
answer to "What comes first?" could still come twice.

**What you keep from a look back is noted in Codex on Windows too.** Codex there held the command back because of the bare date in it, so the first try failed
and you could be asked for permission. The date and the id now stand in quotes. Where Codex holds a command back for its spelling, Bycatch tells your agent how to write it.

**`bycatch check` accepts that you left an agent out.** After `bycatch setup --only claude` it called Codex a problem, and the other way round. It now says "not set up" and still
that Bycatch works. It also starts Codex only where something of Bycatch is in it.

**Claude in the cloud finds the notes of a repository with a `.bycatch.toml`.** Such a file names the inbox, and the cloud plugin looked only at the address of the
repository, so it said that Bycatch is not used there. The plugin is also silent now where the program is set up and a proxy holds its key.

**The health check is gone, and the clean-up stays.** `bycatch health`, its score, and its reading of Backlog.md and Beads files are removed.
Your agent reads your tasks and your code itself, so ask it "How healthy is my backlog?" as before. A script or schedule that runs
`bycatch health` gets an error that says so. Your tasks and notes are not touched. The guide that your agent reads for a clean-up is about a quarter shorter; what you see
and answer is the same.

**A look back at a busy month says what it leaves out.** It still shows at most ten things per project, and now says how many more it found and that
you can see them. Where helpers share the reading, each also reports what was finished or taken back, so that an old wish you dropped later does
not come back as open. Several projects are done one after the other, with numbers that go on.

**An inbox belongs to one person.** The guide to a server of your own told each person to take a key. It now says to share an inbox only
between your own computers and cloud sessions: a colleague with a key would read your notes before you have looked at them. If you have
given somebody a key, take it back, or move to the server where each person signs in. Nothing in the program changes.

**The setup asks only about your projects.** Where tasks and ideas go, your agent asks when the first one comes up, and you can answer for one project or for all.
Whoever knows it already says it at once: `bycatch setup --tasks "Linear, team Web"`.

**A look back asks you once.** Your yes to a project covers all reading in it, for this chat and four hours. Before, your app could ask again for every part.
The list of projects comes without a question. Run `bycatch setup` once more after the update. A look back also ends with one message, and no longer
says the same thing twice. `bycatch lookback PROJECT --part N` is now `bycatch lookback PROJECT`, then `bycatch lookback --part N`.

**The setup ends with what to do next, and names the look back.** The last question, which projects you pick, now comes before the summary and not after it.
The summary tells everybody that the agent can look back at old chats; in v0.8.0 whoever set up a new computer was not told. The projects you used last
stand first in the list. If a look back finds something in a project where Bycatch is off, your agent asks whether to switch it on, so that what you keep is noted.

**Fewer second messages.** When your agent has just looked through its notes, Bycatch no longer asks about the same notes at the end of the turn.
A question about your notes, such as "What comes first?", is answered once.

**What you say about a project is noted in Bycatch too.** Some agents kept a wish or a decision only in a memory of their own, where no other computer and nobody else
sees it. What is only about you or your computer stays there.

**"Clean up the backlog" reaches Bycatch's guide more often.** The list at the start of a session now names `bycatch groom`. Before, only the skill
did, and an agent that did not open it worked without the guide.

**"Yes to all" closes only what is proven.** In a clean-up, a closing that neither the code nor a decision proves now waits for a yes to its
own number. The message says which numbers "all" leaves out.

**The health check leads to the faults that matter.** What most tasks lack, such as a line that says when they are done, is one finding and no
longer hides the rest. For lists of up to 200 tasks it names the pairs worded most alike, to read. Where Bycatch cannot read your tasks, it
says how your agent brings them. The rules are now called `health-6`; the score is made as before.

## v0.8.0 (2026-12-26)

**You choose the projects Bycatch works in, and the words of your chat stay off a server.**

Before you update:

1. **Nothing falls silent.** If you ran `bycatch setup` before, Bycatch goes on working in every project. If you never did, the projects
   with files from `bycatch init` go on as before, and the install line renews only the program: it no longer writes hooks into your
   settings.
2. **The inbox is stored as in v0.7.0,** so nothing is converted, and v0.7.0 can still read it.
3. **With a server the order does not matter.** v0.7.0 and v0.8.0 work with each other's servers. The words of your chat stay off the server
   from the moment a computer has v0.8.0: a computer that still has v0.7.0 goes on sending them.
4. **Run `bycatch setup` once more after `brew upgrade` or `scoop update`,** if you set the computer up with it. The install line
   does that by itself. In a repository with files from `bycatch init`, run that again and commit what it changes. Your choices
   stay. Then restart Claude Code and Codex.
5. **Codex does not ask about the hooks again,** unless you have the plugin for Codex and update that too: its files changed.
6. **The new setting `lines_on_server` comes last,** once Bycatch is updated on every computer: an older version refuses a file that has it.

**New**

- **You choose the projects.** `bycatch setup` asks: only in projects you pick, or in all, later ones too. You can start with a pet
  project. In those you did not pick it is silent, with no list, no question and no note. "Use Bycatch here" to your agent switches it on
  in one more. If you picked one, your agent asks a single time there, after three notes went where they belong, whether you want it in
  your other projects too. The setup still writes no file into any project; only `bycatch init`, for teams, does.
- **On a computer that is set up already** you can choose too: `bycatch setup --everywhere off`. Projects that have notes stay on.
- **A rule stays in view until its branch is merged.** A wish or a rule that went into a file such as `CLAUDE.md` on one branch was
  unknown to sessions on every other branch. They are now shown it, with the branch it is on, until their own files have it or 14 days
  have passed.
- **A reminder in long sessions.** After hours of work the agent hears again, in two sentences, what is worth a note. You don't see it.
  `ask_told = false` turns it off.
- **Claude in the cloud without a script and a key,** for a service with accounts. The connector has three more tools, and a small plugin on
  the Claude account makes cloud sessions use them: they see the notes of their repository, note, and ask for your yes. It says nothing in
  repositories without an inbox. The service is by invitation, so the plugin is not listed yet.

**Changed**

- **The words of your chat stay off a server.** With a shared inbox, what you asked, what the agent said last and five lines of code used
  to go along with a note. Now only its reason, the branch, the commit and the names of its files do, and `bycatch login` says so. To have
  the words there as well, write `lines_on_server = true` under `[buffer]`. `bycatch move` always leaves the words here. What an older
  version sent stays on the server until the note is sorted.
- **Your agent hears from the start what is worth a note.** The first lines of a session now say it: a bug, a risk, a follow-up, a decision
  or a wish of yours that is not part of the task. Before, many agents thought of notes only when they were asked at the end of a turn.
- **Your agent follows a noted wish that fits its task, and tells you.** Before, it could see the wish, build the thing the other way and ask
  afterwards. Anything beyond the task still needs your yes.
- **Fewer second messages.** Your agent is told to look back and sort its notes before it writes to you. Where it did not, the question at
  the end of the turn still comes, and it can write to you twice. A task it told you about is not brought up again only because nobody has chosen yet where tasks go. A list of
  what waits for you no longer comes a second time at the end of the same turn.
- **Tidying looks into the code first.** When your agent sorts notes, cleans up or checks the health of your tasks, it is told to open the
  code and see whether the work is done already. A comment or an old date is no proof. `bycatch health` names what its rules can't see.
- **A project you took out is left in peace.** After `bycatch setup --here --remove` the sessions there no longer say how to come back.
- **`bycatch check` names the plugin for Codex.** It says that the plugin is there and whether you trusted its hooks, also where nothing
  is set up yet. Where a repository has hooks of its own that you did not trust, it says that the plugin does their work.
- `bycatch serve --watcher-key`, for a service with accounts, gives the watcher of the machine an account of its own.
  If you run that service with its scripts: take the old key of the watcher back on the account page and run `sh deploy/hosted/watch-key.sh`
  once as root. A server of your own without accounts needs nothing.

**Fixed**

- **A note no longer takes along an old sentence.** After a session had gone into a worktree, a note could get words that the agent had
  written days before, about something else. Now your last request and the agent's last sentence go with a note only if they belong to the
  work going on right then. Otherwise they are left out.
- An app finds a project by its short name again. "shop" is enough for a project whose inbox has letters and digits behind the name.
- `bycatch move --json` without `--yes` no longer says `"new": 0`, as if there were nothing to move.

## v0.7.0 (2026-12-26)

**A full inbox stays readable, one yes lets in all your projects, and Bycatch is a plugin for Codex too.**

Before you update:

1. **The inbox is stored as in v0.6.0,** so nothing is converted, and v0.6.0 can still read it.
2. **A server of your own first, then the computers.** v0.6.0 goes on working with a newer server. The other way round only
   joining two notes is refused, and both stay.
3. **No new questions.** Repositories you let in stay in, and Codex does not ask about the hooks again.
4. **Run `bycatch setup` once more after `brew upgrade` or `scoop update`,** if you set the computer up with it. The install line
   does that by itself. In a repository with files from `bycatch init`, run that again and commit what it changes. Your choices
   stay. Then restart Claude Code and Codex.
5. **The new setting `in_view` comes last,** once Bycatch is updated on every computer: an older version refuses a file that has it.
6. **You have v0.5.1 or older?** Updating is recommended for safety. Read the steps of
   [v0.6.0](https://github.com/ostrenkiy/bycatch/blob/main/CHANGELOG.md#v060-2026-12-25) first.

**New**

- **A full inbox stays readable.** You see the 20 newest notes. Older ones sleep: nothing is deleted, `bycatch sort --all` lists
  them, and one that fits the file your agent works on is still brought up. What you answered or approved stays in view. When 20 or
  more sleep, your agent tells you once in a while that you can say "clean up". `in_view = 40` under `[buffer]` in the rules file
  changes the number, and 0 shows all.
- **"What comes first?" looks at every note,** also at the sleeping ones, so that the most serious one is not missed.
- **You are no longer asked about what is solved already.** Your agent may close a note that waits for your yes if it names what solved
  it: a commit, a file or an address. It tells you which, "what waits for me?" lists them for seven days, and `bycatch sort ID
  --undo` brings one back. Questions still need your answer.
- **The same thing is noted twice less often.** `bycatch add` shows your agent the older notes about the same file. If one is the same
  matter, it joins the two, and every detail stays.
- **One yes for all your projects.** With a server, each repository needs your yes once on each computer. `bycatch setup --projects`
  lists all that wait, and you answer once: "yes", or "yes to all but 3".
- **Bycatch is a plugin for Codex too.** `codex plugin marketplace add ostrenkiy/homebrew-tap`, then `codex plugin add
  bycatch@bycatch`. Codex asks you to trust its hooks, and your agent offers to fetch the program if it is not there. The
  [guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#the-plugin-for-codex) has the steps. If Bycatch
  works in your Codex already, you need nothing.
- **You hear of a new version,** from the one after this on. A session says it in one line, once a week at most, and your agent updates
  after your yes. Without a server this asks the public download page once a day; `bycatch version --notice off` ends that.

**Changed**

- **Your agent reads the closest tasks instead of being told about doubles.** `bycatch health` no longer names "likely duplicates",
  because on real projects four of five were different work. Now your agent gets the five tasks worded most like a new one, reads
  them and decides. In a test on ten public projects the right one was among the five in 81% of 206 cases. Two open tasks with
  exactly one title are still reported.
- **`bycatch health` shows how old your tasks are,** in four steps, and names the five oldest. Before, it listed nearly every task. Don't
  compare the score with older ones.
- **A clean-up says "Only a comment says so"** where it closes tasks because somebody wrote "solved" and nobody checked the code.
- **A clean-up looks for doubles in a list from another tool too:** your agent now gets the command for it.
- **"Take back 1" from a clean-up works in a new chat too.** `bycatch groom --last` shows how to undo each change.
- **`bycatch check` sees whether Codex trusts the hooks.** If you have not trusted them, your agent in Codex tells you, once a day at
  most, and says how to do it in the app and in a terminal.
- **The old task tracker is gone,** with commands such as `claim`, `ready` and `done`. If you still have tasks in it, none is lost: your
  agent says once how many are left, and `bycatch export` writes them out. If you have the file `.bycatch.rules.toml`, nothing changes.
- `bycatch sort --json` shows the notes in view and counts the others as `asleep`; add `--all` for every one.
- A server always shares its inboxes. `--inbox` and `--allow-query` are no longer needed, and do no harm.

**Fixed**

- In a thread of a Claude project, the question about unsorted notes no longer gets lost when your agent ends a turn without writing
  to you.
- When an agent ends its reply with a question about an older note, nothing comes after it that would hide the question.
- A note you asked for is not called "done" only because it was written down.
- If the install line finds neither Claude Code nor Codex, the command it names for later works in the terminal you have open.

## v0.6.0 (2026-12-25)

**Please update. It is recommended for safety, above all if you use an inbox on a server.**

Before you update:

1. **Your inbox is copied by itself.** This version stores it in a new way, and v0.5.1 cannot open it
   afterwards. Bycatch checks the copy and says where it is; the
   [guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#update) says how to go back.
2. **A server of your own first, then the computers.** Older versions go on working with a newer server.
3. **With a server, each repository asks for your yes once more on each computer.** Your agent asks. Until you
   answer, new notes wait on the computer, and nothing from the server is shown. For Claude's cloud, name each
   repository with its project in the line `trust=` of the setup script, such as
   `github.com/you/site=site-300e`.
4. **Codex asks you to trust its hooks again,** because there is a new one. In the app: Settings, Hooks,
   "Trust all". In a terminal it asks when it starts: "Trust all and continue".
5. **In each repository that you set up with `bycatch init`, run it once more and commit what it changes.** Do it
   when Bycatch is updated on every computer that works there, then restart Claude Code. Your choices stay.
   Until then `bycatch check` says that files are from another version.
6. **New settings in the rules file come last,** once Bycatch is updated on every computer: an older version
   refuses a file that has them.

**New**

- **One line sets up a whole computer.** From then on every Git repository on it has an inbox, and no file is
  added to any of them. The
  [guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#1-set-up-your-computer) has
  the line. If you have Bycatch already, update it and run `bycatch setup`. Repositories that you set up with
  `bycatch init` keep their files and choices.
- **You settle your notes in the chat, in your own words.** Your agent brings up at most three at a time,
  numbered, each with what it would do and why. Answer "yes to 1 and 3, drop 2", or anything else.
- **Cleaning up a backlog is one short message.** You get how many items there are before and after, and at
  most seven numbered changes with the reason. Only what got a yes happens, and "take back 2" in the same
  conversation undoes it. With 20 or more open tasks your agent offers it on the first day, in any tool.
- **Choose in the chat where your notes go, and see that each place works.** Ask your agent. It says which
  tools it found and what it would put where. After your yes it sends one test note to each, reads it back and
  deletes it. Without an agent, `bycatch homes --test` does it for files.
- **An old note comes up when its file does.** When your agent changes a file that an older note is about, it
  gets that note, at most once in a session, and asks you before it does anything. Projects you have already:
  add `show_fitting = true` under `[buffer]` in the rules file.
- **A note remembers where it came from:** the branch, the files, and a few lines of the chat and the code.
  What looks like a password or a key is left out. With a server of your own, the lines go there too. Projects
  you have already: `origin = "lines"`, or `"facts"` without the lines.
- **What did you mention last month and never do?** `bycatch lookback` finds up to ten such things in your old
  conversations with Claude Code or Codex. You choose the project, and it says beforehand about how many
  tokens that takes.
- **The night shift does small things while you sleep.** Tell your agent "do 3 and 5 tonight", and in the
  morning drafts wait for you. It is off until you run `bycatch night --on`, takes at most three items a
  night, and is told never to merge.
- **Ask "Is Bycatch working?"** `bycatch check` looks at the program, Claude Code, Codex, your inbox and the
  places your items go to. Each problem comes with one next step.
- **Ask "What did I catch this week?"** Three lines, counted from your inbox. `bycatch digest --picture
  week.png` draws it, with numbers only.
- **The net beside the chat.** With the plugin, Claude Code shows one line above the prompt, such as `◆ 2 in
  the net · 1 waits for you`. `/net` opens a panel, and `/net off` hides both.
- **An answer finds the session that asked,** also when you give it on another computer, with an inbox on a
  server.

**Changed**

- **Your agent now makes GitHub issues, as it does in Linear and Jira.** Bycatch no longer calls GitHub
  itself. Nothing in your files has to change, but Claude Code or Codex may ask before it writes there.
  `bycatch health --online` is gone: ask your agent for the check. The
  [guide](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md#if-bycatch-made-your-github-issues-until-now)
  says what else is different.
- With `bycatch setup`, tasks and ideas wait for your yes before they leave the computer. `--ask-first none`
  ends that.
- An agent that you told to change nothing no longer notes anything by itself. It tells you what it would
  note. "Nothing else" or "don't fix it" keeps no note back.
- A decision keeps the day it was made. When a note names an earlier day, your agent asks which one counts.
- The end of a turn no longer looks like an error in Claude Code (2.1.163 or later), and the last message
  begins with the answer.
- Sorting, dropping or preparing a note no longer asks for permission after `bycatch init`. Run it again to
  get this. Sending one home still asks.
- Fewer questions on Windows: the agent is told to use Bash if it is there, because in PowerShell each
  `bycatch` command asks.
- `bycatch sort` lists what waits for you first, in colour. Agents and `--json` get plain text as before.
- `bycatch health` starts with a sentence, and a short, clear task is no longer called vague. Scores change
  with it.
- Your reviewers can see what a change left behind: `left_behind = "repository"` under `[links]`. It is off
  until you add it.
- `bycatch show B-1 B-2` shows notes in full, and an agent can use it without asking you.

**Fixed**

- When your agent advised to drop a note and you said yes, the note could be filed instead. Now it is dropped.
- A note that Bycatch confirmed is on the disk, also when the power fails a moment later.
- Tasks you said yes to no longer begin with your agent's advice, such as "Keep: ".
- Hooks no longer run twice where the plugin, a repository and your own settings all have them.
- A list that PowerShell wrote with `>` can be read by `bycatch groom` and `bycatch health --from`.

**If you run a server**

- Install the new `server-update.sh` once by hand before this update: a server does not renew it by itself. It
  notes every update that fails.
- It can wait for your yes before a new version: `bycatch-update --install --approve`, then `bycatch-update
  --to VERSION SHA256`.
- An address that sends more than 6,000 requests or 30 wrong keys in ten minutes is refused for a while. Notes
  wait and are sent later.
- A server that you update by hand no longer keeps its test copy running.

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
3. In Codex, trust the hooks again: in the app under Settings, Hooks; in a terminal it asks when it starts.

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
