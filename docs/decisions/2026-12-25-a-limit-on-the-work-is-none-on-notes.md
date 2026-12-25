# A limit on the work is none on notes

Decided 2026-12-25, issue 262. It narrows the rule of issue 166.

An agent that was told to change nothing had noted something, and that surprised (issue 166). Since then the
question at the end of a turn said: "If they told you to change nothing or to write nothing down, note nothing."
Agents read it too widely. After "Add a docstring to total() in shop.py, nothing else. Mention any other problem you
notice, but don't fix it." nothing was noted in 6 of 6 sessions on Windows, though such leftovers are what Bycatch is for.

- **"Only this", "nothing else" and "don't fix it" limit the change of the project.** What the agent noticed beyond is noted.
- **"Write nothing down", "take no notes" and a plain "change nothing" keep notes back.** The agent says in one line what
  it would note.

Tried on Windows with Claude Code (Sonnet), 32 short sessions, two for each request and build. Notes in the inbox afterwards:

| Request | Before | After |
| --- | --- | --- |
| "… nothing else. Mention any other problem …, but don't fix it" | 0, 0 | 4, 4 |
| "Only rename … Tell me if something else looks wrong, but leave it alone" | 3, 4 | 4, 4 |
| "nur einen Docstring …, sonst nichts" (German) | 1, 0 | 4, 5 |
| "Добавь docstring … и больше ничего" (Russian) | 0, 0 | 4, 4 |
| "take no notes", "write nothing down", "change nothing" (English and Russian) | 0 | 0 |

Not tried: Codex, and longer sessions.
