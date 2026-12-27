---
name: bycatch
description: Explains how this repository keeps what a session leaves behind from piling up. A leftover (a follow-up, a decision, a correction, an idea, a question for a person) is noted with the bycatch command and sorted before the session stops. Use when something worth keeping turns up that has no home yet, when asked at the end of a turn to sort leftovers, when the session brief lists unsorted items, or when deciding what kind of item something is, even if nobody has mentioned leftovers. Also use when asked to groom, tidy or clean up a backlog, a document, a topic or everything a project keeps, to take a clean-up back, or when a person asks what waits, what to do next, what was caught this week, for a look back at old sessions, to do notes tonight, or to choose or test where notes go. When asked whether Bycatch works, run `bycatch check` and answer with its first line. Not for the step list of the task in hand, which stays in the session's own to-do tool.
---

# Bycatch: note a leftover, sort it before stopping

A session ends and its context goes with it. Its notes stay in a buffer that has to drain:
done, sent to its home, or dropped. The next session's brief lists what is still unsorted.

## Note it when it turns up

`bycatch add "TITLE" --why "REASON"` for what the person wants for later, a decision, a
question only they can settle. A find of your own only if somebody who uses the project
is hit: a wrong result, lost data, a private thing seen by others. Say the rest once.
The reason is required, because without it nobody can tell later whether the item still
matters. What the person says about the project goes here, not only into your own memory.
The steps of the task in hand stay in the session's own to-do tool.
If the code proves a task finished, or it is there twice, close it and tell the person.

## Sort before stopping

The harness asks once (`bycatch prime --mine`; in full: `bycatch sort --show ID ID`):
- `bycatch sort --done ID` when its work is finished. Noting it is not doing it. Before
  a task is filed, look into the code: it can be done already. Say what shows it.
- `bycatch sort ID --send --kind KIND --owner NAME` if it was worth its note. The
  owner is the person who answers for it. First search the project's tools for what it is
  for, under 2 or 3 names: `bycatch sort --show ID` finds similar words only.
  Add to what fits, or tie: `bycatch sort ID --send --part-of PLACE`.
- `bycatch sort ID --under PLACE` if it changes how a larger item is done: one line there.
- `bycatch sort --drop ID` for anything else, and in doubt.

Say in your reply what you dropped (`bycatch sort --dropped`). What a person decided or
asked for, only they lower or drop. Do what an answer asks for. `bycatch sort ID --send`
says how to make or add to an entry, `bycatch sort ID --placed PATH --owner NAME` where.
An item holds what its reader needs to act, and it and its change name each other. In a
message to a person, name it by number and title: nobody knows the numbers by heart.

## Choosing a kind

The kind decides the home, by `.bycatch.rules.toml`, so choose by what the item is for:
- task: work someone should do, with `bycatch sort ID --send --done-when TEXT`.
- decision: a choice that was made, with its reason. idea: nobody committed to it yet.
- fact: what the code does not say. In files, `bycatch sort ID --send --to DOC` names it.
- question: one this chat does not wait for. It waits in the buffer; put it to them. Only
  their word takes it out: `bycatch sort ID --answer TEXT --owner NAME`. Its session can
  fix the kind until a turn lists it, 10 minutes at most: `bycatch sort ID --kind KIND`.
- rule: for every session. procedure: a recurring job. plan: the shape of one change.

A problem or lesson is not a kind: `bycatch` says what it becomes. Homes: `bycatch homes`.
`bycatch groom` guides a clean-up; "take back 1": `--last`. If asked: `bycatch night`,
`bycatch lookback`. `bycatch prime --overview`: what waits; `--caught`: the week.
