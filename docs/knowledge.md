# Boards, Claude docs and studies around tq

Where each one is, what question it answers, and whether it is still current. A task can name a line
here, such as "Master doc", or link the thing itself. The repository's other documents are listed in
the [README](../README.md#more).

- **Pointers only.** What a thing says stays in the thing.
- **Every line says which version or date it describes.** When a change to tq makes a line untrue,
  change the line with it.
- **What a task needs stands in the task.** Links to claude.ai open only for the owner's account and
  for people the owner has invited. An agent under that account reads the docs with the Claude Docs
  connector, and the overview and the pitch deck with the artifact tools. Fetching the address does
  not work.
- **New lines come in through `tq`.** It writes the title and the reason into this file, so the
  question, the link and the version belong in the reason:

  ```sh
  tq add "NAME" --why "Current. WHAT QUESTION DOES IT ANSWER? LINK Describes VERSION OR DATE."
  tq sort ID --send --kind fact --to "docs/knowledge.md#Added later" --owner NAME
  ```

  Then commit this file: until it has reached another working tree, `tq` has only its own copy, and that
  for 14 days at most.

## The index

**Current** holds for the version or date it names, and nothing newer replaces it. **Done** is a plan
that was carried out: read it for the reasons, not for how tq is now. **Out of date** was replaced.
Every line was last checked on 2026-12-24.

| State | What | The question it answers | Describes | Kept by |
| --- | --- | --- | --- | --- |
| **Current** | Overview: [tq: how it works and where it stands](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB), 18 boards | How does tq work, who is it for, where does it stand and what comes next? [Board by board](#the-overview-board-by-board) | commit `a1b53a9`, 2026-12-24 | ostrenkiy |
| **Current** | Master doc: [Project context layer for coding agents](https://claude.ai/artifact/SVx6spjjXPRQTfToJ21fBb) | What is tq for, what was decided and why, what is the evidence, and what is still open? | 2026-12-21, with three decisions of 2026-12-22. It still speaks of the loop as planned; the loop was built on 2026-12-22. What it calls slice two is [issue 22](https://github.com/ostrenkiy/tq/issues/22) | ostrenkiy |
| **Current** | Proposal: [How tq keeps trash out](https://claude.ai/artifact/9wAQpwqjbAmmmrq4KP3mjB) | Which leftovers get an entry, a quiet detail or nothing, how does grooming work, and what is the evidence? | 2026-12-24. What is to be built: issues [40](https://github.com/ostrenkiy/tq/issues/40) and [43](https://github.com/ostrenkiy/tq/issues/43) | ostrenkiy |
| **Current** | Study: [We linted 765 backlogs written by coding agents](../corpus/report/linted-backlogs-draft.md), a draft | How messy are the task lists that agents write to, and how often is a "likely duplicate" wrong? [How it was made](../corpus/README.md) | the run of 2026-12-15 with rules `health-3`, which `tq health` still uses | ostrenkiy |
| **Current** | Baseline: [Context-health baseline](context-health/baseline-2026-12-22.md) | What were the numbers before the trial, and how are they taken again? | commit `bcec62c`, 2026-12-22; compared again about 2027-01-05 | ostrenkiy |
| **Current** | Comparison: [Context glue for coding agents: idea and three nearest products](https://claude.ai/artifact/8iV8N1BoxpYaWTMKCaAn61) | What do Entire, SageOx and Beacon do, and what do they leave to others? | their public pages, read on 2026-12-16; none was tried. The idea has moved on since: see the master doc | ostrenkiy |
| **Current** | Build brief: [Shared inbox for tq](https://claude.ai/artifact/EWBDJEBqKhC9vyNmConExv) | What does the inbox on a self-run server have to do, in which steps, and when is it done? [Build plan](shared-inbox-plan.md) | the plan of 2026-12-24. How far it is built: the status in the build plan | ostrenkiy |
| **Current** | Comparison: [A shared inbox for tq](https://claude.ai/artifact/6mmYnbzWCzLT3kzzxsZVuH) | Why a server people run themselves, and not local only, GitHub or a hosted one? Could a hosted one be sold? | public pages read on 2026-12-24 and commit `1e9b5fb`; no competitor was tried | ostrenkiy |
| **Done** | Build handoff: [Context health, slice one](https://claude.ai/artifact/KXHyiGF8gTXtD6RGm1Crdy) | What was the loop to do, and what do the hooks of Claude Code and Codex allow? | the plan of 2026-12-21, built by 2026-12-22. As built: [DESIGN.md, section 11](DESIGN.md#11-the-loop) | ostrenkiy |
| **Done** | Tracker spec: [tq v1 build spec](https://claude.ai/artifact/6M3eFnJLuUMzVfKi39Vqdd) | What was the tracker to do? | the plan of 2026-12-10, revision 15. [SPEC.md](SPEC.md) is a copy in this repository. As built: [tracker.md](tracker.md) | ostrenkiy |
| **Done** | Study plan: [Backlog health check and report](https://claude.ai/artifact/6kny2QaxVFkF6W2aUxk7mS) | Why was `tq health` built, and what was the study to find out? | the plan of 2026-12-13. What came of it: the study above and [`tq health`](tracker.md#backlog-health-check) | ostrenkiy |
| **Out of date** | Pitch deck: [The task tracker you never open](https://claude.ai/artifact/UVin8r1f6ucM83ySPo6Sw9) | How was tq first pitched? | 2026-12-10, when it was to be a tracker. What it is now: the [README](../README.md) and the master doc | ostrenkiy |

## The overview, board by board

All 18 are current, describe commit `a1b53a9`, 2026-12-24, and are kept by ostrenkiy. They were made for
commit `7b8fa17`. The work they led to is filed as issues 14 to 25, 28 and 29, of which 15, 25 and 29 are
done.

| Board | The question it answers |
| --- | --- |
| [1 · tq on one page](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Main) | What is tq, where does it stand, and what needs the owner? |
| [2 · How the idea got here](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Story) | How did the idea change from 10 to 21 December, and what is left to other tools? |
| [3 · The life of a leftover](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Leftover) | What can happen to a leftover on its way out, and why is it built that way? |
| [4 · Eight kinds, four homes](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Kinds) | Which kinds are there, where does each one go, and what is not a kind? |
| [5 · What happens during a session](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Session) | When do the hooks run, what do they say, and how do Claude Code and Codex differ? |
| [6 · What is inside](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Inside) | Where does tq keep things, and what can leave the machine? |
| [7 · The tracker underneath](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Tracker) | How does the old tracker work, and why is it still there? |
| [8 · Commands of the loop](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-LoopCommands) | What do `sort`, `add`, `init`, `prime` and `hook` take, and what do they answer? |
| [9 · Commands of the tracker](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-TrackerCommands) | What do the sixteen commands of the tracker do? |
| [10 · Health check and shared rules](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-AnywhereCommands) | How does `tq health` score, and what do the exit codes and environment variables mean? |
| [11 · Set-up files and the plugin](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Plugin) | What do `tq init` and the plugin set up, and which commands run without asking? |
| [12 · What agents are told](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Told) | What do agents read about tq, word for word? |
| [13 · Ten kinds of user](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-People) | Who would use tq, and what works for each of them today? |
| [14 · One day with the loop](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Day) | What happens on one day with the loop, and when a worktree is thrown away? |
| [15 · Who decided what, and why](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Choices) | What did the owner decide, and what did the agent choose? |
| [16 · Built, tested, used, proven](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Status) | What is built, tested and used, and what can the trial show? |
| [17 · The gaps](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Gaps) | What is missing or can lose something, most serious first? |
| [18 · What is next](https://claude.ai/artifact/LbPrMZkTfrT4gmT88tBzLB#artboard-Next) | What is planned, what would change in the plan, and which decisions wait for the owner? |

## Added later

`tq` writes new lines here, each with the day it was added. Whoever edits this file next can move
them into the table. Keep this section last: without a heading in `--to`, `tq` writes at the end of
the file.
