# The night shift takes one item for one yes

2026-12-25 · Owner: ostrenkiy

> **Replaced on 2026-12-27:** the night shift is gone. [Bycatch becomes small](2026-12-27-bycatch-becomes-small.md) says why.

ostrenkiy chose the night shift on 2026-12-25 (issue 137): off until a person switches it on, at most three items a night, only
items that say when they are done and that a person let it have, a draft each and never a merge, and one message in the chat
in the morning.

Chosen by Claude while building it, not yet confirmed:

- **A yes is for one try.** What failed, or was begun by a run that died, waits for the person. Otherwise it would fail
  again every night and use up their plan.
- **The marks are in the inbox** and not on one computer, because the yes can come from a phone or a cloud thread and the
  run can be on another machine. That took four columns. They are in version 6 of the format, which no release had yet, so
  that nobody is locked out by a version of its own. A program that does not know them would leave the text of a mark
  behind after a sort, and would keep a yes when the item changes.
- **A run gets one item at a time.** So the limits are checked by the program between two items, and what a run did not
  get to stays free for the next night.
- **Only leftovers in the inbox,** and not tasks that are in a tracker already. To let the night have one of those would
  need a mark there that every tracker has.
- **Bycatch cannot stop an agent from merging.** It tells the run not to, and tells the person to protect the main branch.
  Hooks that refuse such commands would work in one app only and could be gone around, and would look like a lock.
- **No permission rule comes with it.** An agent that gives the night shift something should be asked first. The price is
  that a person has to watch the first run once, and allow what it asks for.
- **Ending one yes with another:** an item that waited for a yes to be filed no longer waits once it is let. After a night
  that failed it is an ordinary leftover.
