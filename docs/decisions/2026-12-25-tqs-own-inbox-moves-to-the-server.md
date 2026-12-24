# tq's own inbox moves to the server before the trial ends

2026-12-25 · Owner: ostrenkiy

The owner decided that both of their computers use one inbox on their server now and not after the trial
of issue 16, about 5 January 2027. They want to use what is meant for working on several machines, and
accept that the result of the trial gets less exact. It is still judged item by item.

How it was done, chosen by the agent that did it:

- **The inbox of the Windows computer went to the server as a file.** All 62 items were compared over the
  internet afterwards: outcome, kind, address, owner, session and time were the same. Items go on from B-63.
- **The MacBook's inbox had nothing open, and stays there.** Its six items have numbers that stand for
  other items on the server.
- **What the trial needs is kept:** the last state of the Windows inbox in
  `~/.local/share/tq-backups/2026-12-25-before-the-shared-inbox` on that computer, the MacBook's inbox and
  its copies there, and everything newer on the server. A new item says with whose key it came.
- **New cloud threads of the project use the server too**, through the cloud environment `tq`, which the
  owner chose for the project on the same day.

To go back: take `TQ_SERVER` and `TQ_TOKEN` away on both computers and copy the server's `buffer.db` to
one of them. Tried on copies.
