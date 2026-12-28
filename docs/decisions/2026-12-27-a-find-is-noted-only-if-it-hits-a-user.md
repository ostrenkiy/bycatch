# A find is noted only if it hits a user

2026-12-27 · Owner: ostrenkiy

Bycatch told an agent to note whatever is "worth doing or remembering", and to keep as a line under a larger task whatever it was in doubt about. An
agent that is asked for more notes makes more. The list then grows with things that hit nobody, and the person sees less of what matters. A session
that saw that a task was finished made a note of it, and the task stayed in the list.

The owner chose all of this together:

- **The person comes first.** What they want for later, what they decide and what only they can settle is always noted.
- **An agent's own find has to hit somebody who uses the project:** a wrong result, lost data, someone who sees what they should not. The note says who and how.
- **A small fault in a file that is changed anyway is repaired at once,** unless the person limited the work. Anything else is said once and noted nowhere. (Since 2026-12-28 it is left out where it does not belong to the answer: [one line beside the answer](2026-12-28-one-line-beside-the-answer.md).)
- **In doubt it stays out.** This replaces "in doubt a detail" of 2026-12-24. A detail is now what changes how a larger item is done. What was dropped can still be brought back for 14 days.
- **A task that the code proves finished, or that is there twice, is closed without a question,** and the agent tells the person. A closed task can be opened again. This replaces,
  for these two cases, that a task needs a yes. A clean-up of the whole list still waits for one.

Chosen by Claude while building it, and easy to change:

- **The question about what was only told follows the same measure.** Otherwise it would ask for the ideas that the session was told to leave out. Ideas and
  recommendations still count where they were the job, as in an analysis: that is the case the question was made for (issue 109).
- **The line in the brief is longer,** about 80 tokens more in each session. The limit for the brief grows from 2,000 to 2,350 characters, so that the line takes no place from the notes.
- **A repository that files every leftover (`details = "entry"`) keeps its own wording for sorting.** It asked for that.

What this can cost: a find that would have been useful later, and that hits nobody today, is said once and then gone.
