# How an entry looks in a tool that the agent fills

2026-12-25 · filed by ostrenkiy as issue 150 · the shape chosen while building, by the agent

What `bycatch sort ID --send` prints for a task, an idea, a decision or a fact says how the entry looks. The
words about the place in `.bycatch.rules.toml` win, so a project that wants a label or an assignee says so there.

- **An idea** gets the type or the label for ideas that the tool has. If it has none, its title begins with
  "Idea: ". The agent makes no new label, because labels belong to a whole team.
- **The owner** is a line in the text, as in the issues that Bycatch makes on GitHub. Nobody is assigned, because
  that can notify people, and a name in Bycatch is not always an account in the tool.
- **An entry for the same work that is there already** gets one line under the heading Details, with the reason, the
  done-when and the owner. It is no comment, for the same reason as a small detail is none.
- **What the entry says already stays.** Most tools take a whole new text, so the agent reads it first, sends all
  of it back with the line added, and reads it again.

**Why.** In nine runs on 25 December 2026 fresh agents did each of these in different ways, and in 4 of 9 an addition lost
its done-when and owner. In the repeated GitHub test an older Codex model replaced the text of two issues.

Rules, procedures and plans go into files, so for them nothing is added.
