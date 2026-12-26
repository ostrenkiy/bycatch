# A question about the notes is answered once

2026-12-26 · Owner: ostrenkiy

Asked "What comes first?", the agent read the notes, looked into the code and answered. Then the question at the end of the turn came, it found
nothing to note, and it said the same again in short (issue 318). A turn that did nothing but read through Bycatch was left alone already, but
a good answer to this question needs more than that.

Chosen by Claude while building it, not yet confirmed:

- **A turn that begins with the list of the notes and edits no file brings no question about what was only told.** The list is `sort` alone or
  with `--all`, `prime --overview` or `--caught`, `health` and `digest`. In recorded sessions the agents began such an answer
  with the list, and work with the files of the project.
- **The question is put off and not spent.** It comes at the end of the next turn that is about something else. If there is none, what the agent
  saw on the way and only told is not asked about. A review that begins with the list of the notes is the case where that costs something.
- **What the session noted in that turn is still asked about,** but not what the person asked to have noted. In a cloud session they wrote "note this for later" with
  a sentence, read that it was noted, and then the whole answer once more. So a note is passed over where every longer word of its title is in the person's message of that turn, and
  the reply names it. It stays unsorted, and the next session sorts it. A title in the agent's own words is asked about as before.
- **A turn that only read notes and noted something brings no look back** at what was only told. That too is put off and not spent.
- **A plain `prime` does not count,** because some projects have every session run it first.
- **An edit through the shell is not seen.**
- **In Codex the same rule reads the record of Codex.** Its versions write the use of a tool in different ways. What is not recognised brings the question as
  before. The forms come from the source of Codex, and no real session there has been tried yet.
