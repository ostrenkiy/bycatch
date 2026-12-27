# The net beside the chat is part of the Claude Code plugin

2026-12-25 · Owner: ostrenkiy

> **Replaced in part on 2026-12-27:** the panel is gone. The line above the prompt stays. [Bycatch becomes small](2026-12-27-bycatch-becomes-small.md) says why.

ostrenkiy chose the idea on 2026-12-25 (issue 129) and liked the line "2 in the net" in a trial on their computer. After
seeing the first panel they decided the same day:

- **The panel is an extra and never opens by itself.** They would mostly settle notes in the chat, in their own words.
- **The line above the prompt leads into the chat.** "Go through them" asks the agent to bring up what waits.
- **It has to look better.** The first one was a list of grey blocks. Now a net in dark water moves above a short list.

Chosen by Claude while building it, not yet confirmed:

- **The panel has no rules of its own.** It lists what `bycatch sort --json` says, and a button runs the command a
  person would type. So the checks are the same in the chat, the terminal and the panel. For this, the list now also
  says where each kind goes (`goes_to`).
- **A press counts as the person's word.** It runs with `BYCATCH_ACTOR_KIND=person` and the name from git.
- **What a command cannot finish goes to Claude as a message**, and only after a press. The message names the note by its
  number, never by its title: a title can come from somebody else and must not speak as the person.
- **The picture is computed in the plugin and drawn as one SVG that moves by itself.** A panel can run no code of its own in
  the app. After a press the net shows what left or fell in, and goes on. Who asked their system for less motion sees it stand
  still. In a terminal the net is made of `◇`, `◆` and `◈`.
- **One note is open at a time,** what waits for the person first. All others are one line each, eight before "Show more".
- **No setting in the rules file.** Whether somebody wants a panel is theirs to say, not the project's, so
  `/net off` is kept on their computer.
- **Codex gets no panel for now.** No documented way to draw one there was found. The same questions come in the chat, as
  they do in cloud sessions and in runs without a screen.
