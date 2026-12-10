---
name: tq
description: Explains how this repository's shared task backlog (the tq command) is used so that work outlives the session that found or started it. Use when choosing what to work on or resuming unfinished work, when stopping before a task is finished, when something out of scope turns up that is worth a follow-up, when a question needs a person, or when the backlog needs tidying, even if nobody has mentioned the backlog. Not for the step list of the task in hand, which stays in the session's own to-do tool.
---

# tq: a backlog that outlives the session

A session ends and its context goes with it. The backlog holds the work that would be lost or stuck at that point, so that the next session, another harness or a person can carry on without this conversation. Every session working in this repository shares it, which is also how parallel sessions avoid doing the same task twice.

A block of backlog state (this session's claims, the top of the ready queue, the open questions) normally arrives at the start of a session; `tq prime` prints it when it is missing or stale, and `tq --help` lists the commands. The harness is set up to let a `tq` command run freely only when it is the whole command line: inside a pipe or a chain it can be held for approval or cut off from its store.

## What belongs in the backlog

The test is whether something would be lost or stuck if the session ended now. That covers tasks another session may pick up, things found mid-task that are out of scope, unfinished work with a handoff note, questions and problems for a person, and lessons worth keeping. The steps of the task in hand stay in the session's own to-do tool, because nobody else needs them and every entry in the backlog is read by each later session.

## A task is a brief for a session with no memory

Whoever picks a task up has none of this conversation: not the files read, the decisions made, or the names coined along the way. So `tq add` takes the goal as the title, the reason and context as `--why`, and what finished looks like as `--done-when`, repeated once per checkable criterion. A task without a done-when is not handed out, because nobody could tell when to stop.

## Working on a task

`tq claim --next` takes the top ready task and prints its brief; the claim is what tells other sessions the task is taken. `tq done` closes it with `--outcome`, one line written for a person, and `--evidence`, what proves it.

When the session stops before the task is done, `tq note --handoff` records where things stand, what is left and what was ruled out, and gives the claim back; without it the next session starts the task from nothing. A claim also lapses after hours without a command from its holder, since a session can end without saying so. What the next session would otherwise learn the hard way goes in with `tq note --lesson gotcha` (or `decision`, or `howto`) and comes back beside the tasks it matches.

## Follow-ups

A follow-up is worth filing when a later session would lose real time rediscovering it, or when it will not happen unless it is written down. What the next reader would notice within minutes is noise in the queue. When `tq add` finds a likely duplicate it creates nothing and lists the matches; `--dup-of` folds the report into the existing task, so there is one task with two reports instead of two tasks nobody connects.

## Questions for a person

`tq ask` is for what only a person can settle: a decision that is theirs, an approval, or a problem such as access no session has. It parks the task, so other work can go on while the answer is pending. People do not watch the backlog; they read a digest with these questions at the top, so each one needs to stand on its own. Choices of naming and style are the session's to make and note.

## A clean backlog

The backlog is clean when `tq groom` reports nothing to fix. Each finding comes with the commands that resolve it; what waits on a person is listed apart and does not count. Canceling or merging a task that a person filed needs that person's word, and the command is refused without it. `tq reopen` undoes a cancel or a merge.

## Splitting and delegating

Splitting a task into children with `tq add --parent`, or handing a part to another session or a subagent, pays off when the part needs different context, can run in parallel, or will not fit in this session. Otherwise doing it here is cheaper, because every handoff starts cold. When its last child closes, a parent comes up for a completion check by a session that did none of the children, since an author's own check finds less.
