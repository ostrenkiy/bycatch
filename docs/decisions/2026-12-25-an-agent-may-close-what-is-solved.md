# An agent may close what is solved

2026-12-25 · Owner: ostrenkiy

A note that waits for a person's yes could leave only by their word, also when the work was long done. So they were asked about things that
were no question any more, and an inbox that nobody answers kept them. The owner chose: an agent may close such a note if it is solved,
with proof, and tells them (issue 271).

The details were chosen by Claude and can be changed later:

- **`sort --done ID --proof TEXT`.** The proof names a commit, a file of the repository or a web address. Bycatch checks that a file is there and that
  a commit looks like one, and nothing more: it runs no Git, and only a reader can tell whether it proves anything. Without a proof the agent
  is refused as before.
- **The person hears of it twice.** The agent is told to say it in its reply. Because nobody may read that reply, the overview
  ("what waits for me?") lists what was closed this way for seven days, with the proof.
- **`--undo` brings it back for 14 days,** waiting for the yes as before.
- **Only what was prepared for a yes.** A question still needs an answer: that an agent found one does not mean that the person would have given it.
  A prepared clean-up is no work that something can solve.
- **The proof is kept with the outcome,** where a refusal keeps who said no. So the inbox has no new format.

**Not tried yet:** how often real agents close a note that was not solved. In the test with public projects two clean-ups that could read the code
closed no bug by mistake, but by text alone 3 of 50 tasks would have been closed that were solved only later, each time because of a comment.
That is why a proof has to name something to look at.
