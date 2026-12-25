# The net beside the chat is part of the Claude Code plugin

2026-12-25 · Owner: ostrenkiy

ostrenkiy chose the idea on 2026-12-25 (issue 129) and liked the line "2 in the net" in a trial on their computer.
Chosen by Claude while building it, not yet confirmed:

- **The panel has no rules of its own.** It lists what `bycatch sort --json` says, and a button runs the command a
  person would type. So the checks are the same in the chat, the terminal and the panel. For this, the list now also
  says where each kind goes (`goes_to`).
- **A press counts as the person's word.** It runs with `BYCATCH_ACTOR_KIND=person` and the name from git.
- **What a command cannot finish goes to Claude as a message**, and only after a press. The message names the note by its
  number, never by its title: a title can come from somebody else and must not speak as the person.
- **It opens by itself once in a session, at the first catch**, and does not take the keyboard. Once closed by hand,
  it stays closed until `/net`. The line above the prompt is there only while something is in the net.
- **No setting in the rules file.** Whether somebody wants a panel is theirs to say, not the project's, so
  `/net off` is kept on their computer.
- **Codex gets no panel for now.** No documented way to draw one there was found. The same questions come in the chat, as
  they do in cloud sessions and in runs without a screen.
