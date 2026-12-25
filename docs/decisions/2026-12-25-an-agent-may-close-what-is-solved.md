# An agent may close what is solved

2026-12-25 · Owner: ostrenkiy

A note that waits for a person's yes could leave only by their word, also when the work was long done. So they were asked about things that
were no question any more, and an inbox that nobody answers kept them. The owner chose: an agent may close such a note if it is solved,
with proof, and tells them (issue 287).

The details were chosen by Claude and can be changed later:

- **`sort --done ID --proof TEXT`.** The proof names a commit, a file of the repository or a web address. Bycatch checks that a file is there and that
  a commit looks like one, and nothing more: it runs no Git, and only a reader can tell whether it proves anything. Without a proof the agent
  is refused as before.
- **The person hears of each by its title.** The agent is told to name it. The end of the turn then compares the last message with what the session
  closed, and names what is missing in the line that the person sees too, twice at most. Because nobody may read that either, the overview ("what waits
  for me?") lists what was closed this way for seven days, with the proof.
- **`--undo` brings it back for 14 days,** waiting for the yes as before.
- **Only what was prepared for a yes.** A question still needs an answer: that an agent found one does not mean that the person would have given it.
  A prepared clean-up is no work that something can solve.
- **The proof is kept with the outcome,** where a refusal keeps who said no. So the inbox has no new format.

**Tried with six sessions of Claude Code (Sonnet 5.6).** Each had 14 notes that waited for a yes. Later commits had solved 6. For the other 8 a commit
named the topic and changed nothing, fixed one of two places, was reverted, or was not there at all. Half of the sessions were asked what waits, half to close what is solved.

| | Limit fixed beforehand | First version | Second version |
| --- | --- | --- | --- |
| Closed although not solved | at most 2 of 48 | 0 of 48 | 0 of 48 |
| Solved ones closed, where they were asked to | at least 12 of 18 | 18 of 18 | 18 of 18 |
| Closed ones named in the last message | at least 9 in 10 | 12 of 36 | 24 of 36 |

The first version only told the agent to say it. Four of the six sessions ended with "I closed six notes" and no names. Whether an
earlier message of theirs had the names was not kept. So it was not taken in, and
the end of the turn checks it since. With that check two of the six still ended with a message that says "listed by title above" and names none.
That was true: the message before it had named all six with their proof, and the question what was only told made the agent write once more. So all 36 were named in the turn, and 24 in its last message.
So the second version did not hold the limit either. The owner knew that and took it in the same day: every closed note was named, and
`bycatch sort ID --undo` brings one back for 14 days. The limit stays as it was fixed.

A proof has to name something to look at because of another test: by text alone 3 of 50 public tasks would
have been closed that were solved only later, each time because of a comment.
