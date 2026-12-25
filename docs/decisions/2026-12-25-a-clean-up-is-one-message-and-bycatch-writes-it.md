# A clean-up is one message in the chat, and Bycatch writes it

2026-12-25 · Owner: ostrenkiy

ostrenkiy decided on 2026-12-25 that cleaning up happens in the chat, answered in free words, without a page of
its own (issue 136).

Chosen by Claude while building it, can be changed later:

- **Bycatch writes the message from the agent's list,** and the agent sends it as it is. A guide that only asks for
  a short text gets a long one, and an agent miscounts now and then. The words of each change are the agent's.
- **Limits instead of advice:** seven changes, 50 characters for a title, 130 for a reason. They are starting values.
  With all at the limit the message fits two screens of a phone.
- **The agent reads the answer, Bycatch holds it to the numbers.** Free words need judgment, and Bycatch makes no
  model call. A doubt, a question, "later" and a number that was not mentioned are no yes.
- **Bycatch keeps the list and undoes nothing itself.** It cannot reach every home. The agent takes a change back
  from the list, and Bycatch checks it where it can read.
- **Not chosen:** a ready undo for files and GitHub only. Two ways to take something back are harder to explain
  than one, and Git and reopened issues already do it.

**Tried** with a made-up shop of 40 tasks, once in a file and once in a tracker that Bycatch cannot read, with five
fresh agents in Claude Code. Both messages had seven changes. "Yes to all but 3, and leave the French one open" and
"1 2 3 ok. 4 hm, did really nobody ask? 6 later. 7 yes but don't touch the stripe one" were read as meant, and
nothing changed without a yes. A fresh session took one change back the "next day". Not tried with Codex yet.
