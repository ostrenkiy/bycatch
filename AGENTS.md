<!-- tq:begin -->
## Leftovers (tq)

A session ends and its context goes with it, so this repository keeps a buffer for leftovers behind the `tq` command: what is worth keeping and has no home yet, such as a follow-up, a decision, a correction, an idea, or a question for a person. The steps of the task in hand stay in the session's own to-do tool.

A leftover is noted with `tq add` when it turns up, and `--why` takes the reason, because without it nobody can tell later whether the item still matters. Before the session stops, it sorts what it noted: `tq sort` lists the items, and each is done, sent to its home, or dropped, so that they do not pile up.

If no brief of unsorted leftovers is in context yet, run `tq prime`: it prints one, and without it a session cannot see what earlier sessions left. The `tq` skill explains how to choose a kind and how to sort.

When the work has an item, the change and the item name each other. A change without one is fine. Commit message and pull or merge request name it in the form its tool knows (`Closes #12`, `Fixes ENG-12`), or by address. If the item does not show the change by itself, add the address of the change there.
<!-- tq:end -->

## Decisions and build notes

Each decision, and the choices made while building a change, is a file of its own in `docs/decisions/`: `YYYY-MM-DD-what-it-is-about.md`, with a title, the day and the owner, and the reasons. Two branches that add to one shared file clash when they are merged. So nothing is added to `DECISIONS.md` any more; what is in it still holds unless a newer file says otherwise.

## Issues

Tasks and ideas of this repository are GitHub issues, and the status of an issue says where it stands. `Todo` comes before `Backlog`; the owner says what goes there. Set `In progress` when you start, so that no other session takes the same one: `gh api -X PATCH "repos/{owner}/{repo}/issues/N" -f status="In progress"`. A linked pull request moves it on from there.

- Type `Idea`: nobody has committed to it, so ask the owner before building it.
- Label `needs-decision`: part of it is for the owner to decide. When that is settled, note the decision with `tq add` and take the label off.
