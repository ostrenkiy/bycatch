<!-- tq:begin -->
## Leftovers (tq)

A session ends and its context goes with it, so this repository keeps a buffer for leftovers behind the `tq` command: what is worth keeping and has no home yet, such as a follow-up, a decision, a correction, an idea, or a question for a person. The steps of the task in hand stay in the session's own to-do tool.

A leftover is noted with `tq add` when it turns up, and `--why` takes the reason, because without it nobody can tell later whether the item still matters. Before the session stops, it sorts what it noted: `tq sort` lists the items, and each is done, sent to its home, or dropped, so that they do not pile up.

If no brief of unsorted leftovers is in context yet, run `tq prime`: it prints one, and without it a session cannot see what earlier sessions left. The `tq` skill explains how to choose a kind and how to sort.
<!-- tq:end -->

## Issues

Tasks and ideas of this repository are GitHub issues, and the status of an issue says where it stands. `Todo` comes before `Backlog`; the owner says what goes there. Set `In progress` when you start, so that no other session takes the same one: `gh api -X PATCH "repos/{owner}/{repo}/issues/N" -f status="In progress"`. A linked pull request moves it on from there.

- Label `idea`: nobody has committed to it, so ask the owner before building it.
- Label `needs-decision`: part of it is for the owner to decide. When that is settled, note the decision with `tq add` and take the label off.
