# Only a person at a terminal sees colours

2026-12-25 · Owner: ostrenkiy

Aleksandr loves the net and wants the product itself to feel polished, so what a person sees in the terminal now looks like it: a diamond for each item, orange for what was caught, "2 in the net" at the top. Agents, scripts, pipes and `--json` get the same plain text as before, because they read it by its words and every colour code costs them tokens. Whoever has a terminal and is not known to be an agent counts as a person.

- **Which commands:** the list of `bycatch sort`, and the one line that `add` and `sort` answer with. The start of a session is read by agents and stays plain, and so do the other commands until somebody misses it there.
- **What waits for the person comes first,** and the list fits on 24 lines. What is cut is counted, with the command that shows it.
- **Text by others stays data.** The colours go past the writer that escapes control characters, so `look.go` cleans every title and reason itself first. A test holds it to that.
- **Colours are two of the 256 that terminals share,** 202 and 30, which can be read on dark and on light. `NO_COLOR` turns them off and keeps the diamonds, whose shape alone says what waits for a person.
- **`?` instead of ◈ in the classic console of Windows.** Its font draws ◈ as a small box, seen on Windows 11. Windows Terminal shows all of them.
