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

## After the first runs with the new words, on the same day

Three runs with Opus 5.6 did all of this alike. Of three with Haiku 5.5, two never saw the words: they made or looked up entries
first and went straight to `--placed`, which took the address. So `--placed` now records nothing for an item
that this session was not handed by `--send`. It prints the same words, and the call after that records.

- What counts is the hold that `--send` puts on the item for 15 minutes, so the inbox keeps nothing new. Whoever takes
  longer is shown the words once more.
- The call ends with an error and says so in its last line. In a later run Haiku read only the end of the output and took
  the item for recorded.
- A person is not held up, and neither is an entry in a file of the repository.

**27 more runs**, three for each of three models on Linear, Notion and Jira: Opus 5.6 and Sonnet 5.6 did every point right in 18 of 18.
Haiku 5.5 had no clean run in 9: it made second entries in 5 and shortened reasons in 7, also where it had read the
words. So the words are not tuned further for it, and the guide says to sort with a larger model. Codex was not tried with
these words.
