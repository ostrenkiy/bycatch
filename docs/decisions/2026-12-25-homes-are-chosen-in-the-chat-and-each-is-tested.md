# Homes are chosen in the chat, and each is tested with a note

2026-12-25 · Owner: ostrenkiy

> **Replaced in part on 2026-12-27:** the test note and the suggestions are gone, and the agent asks one question instead. Homes are still chosen in the chat, and the last point below still holds. [Bycatch becomes small](2026-12-27-bycatch-becomes-small.md) says why.

ostrenkiy chose on 2026-12-25 to choose homes in the chat and not on a page: one message with a suggestion for each kind,
an answer in their own words, then a test note to each home (issue 130). How it is done was chosen by Claude while
building it, not yet confirmed:

- **A home works once a note was read back from it, not once it is chosen.** Bycatch accepts an address that leads nowhere,
  and in the test of real homes a connector led to a dead site twice. So the agent also says which site it reached.
- **The program tests the homes it writes to itself. The agent tests those that only it reaches,** with its own tools and a
  title that holds a code, and gives the address and the title that it read back. Bycatch cannot open that address, so it
  takes the agent's word for it. The code only shows that the title belongs to this test and not to an older one.
- **A test note is read by its address, never by a search.** Notion's search missed new pages for up to a minute.
- **The person's yes covers the deletion.** Notion's connector deletes a page only when the person asked for it, so the one
  message says beforehand that a test note comes and goes.
- **What works is remembered on this computer, for each home and for each agent.** Claude Code and Codex have connectors
  of their own. A home with another name is tested again.
- **Only homes that a real note has reached are suggested.** Others can be chosen, and the test shows whether they work.
- **The agent names the tools of its own account,** because Bycatch sees only the connectors that stand in files.
- **A question this chat waits for is no leftover,** also when it is about something else than homes. In a try the agent
  noted its own question and sent a second message after the proposal. An offer to do more is still one, because it is lost if nobody
  answers. So the texts say the difference, and the look back at the end of a turn is not skipped when a reply ends with a question.
