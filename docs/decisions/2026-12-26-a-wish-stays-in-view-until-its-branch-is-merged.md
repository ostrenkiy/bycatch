# A wish stays in view until its branch is merged, and is followed without a question

2026-12-26 · Owner: ostrenkiy

A session wrote a wish of the person into `CLAUDE.md` on its branch and sorted the note. The note had left the inbox, the branch was not merged, and the
session on the next branch built the opposite. In another case the wish was in the inbox and in view, and the session still built the thing the other way and
asked only afterwards.

The owner decided that an agent follows a noted wish that says how the thing it is building should be, without asking first, and says so in its reply. Anything
beyond the task still needs their yes.

The details were chosen by Claude and can be changed later:

- **What is shown again:** rules, decisions, facts and the like that went into a file of the repository. Not tasks and ideas: they bind nobody.
- **How it is known that the file here lacks it:** no passage has at least half of the title's words. Git is not run. A rule that was written in quite other
  words is passed over where the other branch can be read on this machine. Where it can't, it can be shown for up to 14 days although the file has it.
- **How long:** as long as the copy of a sorted item is kept, 14 days. No new storage, so it works with a server of an older version.
- **The brief may take 1,750 characters instead of 1,550,** and lists three such items at most. `bycatch sort` lists all, with reasons.
- **The look back comes before the last message.** The brief asks for it, and the hook at the end of a turn asks only a session that did not do it. So the
  person reads one message.
- **A task without a chosen home counts as put to the person once the reply names it.** Before, the hook asked for it again at the end of the turn, and the person
  read the same list twice. What nobody named is still asked about.
- **A note that the session has just read in `prime --mine` is not asked about again.** Agents looked back, left a note unsorted because no home was chosen, and
  were asked about the same note after their message. The price: an agent that reads the list and does nothing is not reminded in that session. The next session sees the note.
- **A reminder in long sessions:** about 70 tokens each time the record of a session has grown by 600 KB, beside the result of a tool. It goes by `ask_told` and has
  no setting of its own.
