# Nothing in doubt waits

2026-12-28 · Owner: ostrenkiy

A person who did not ask to be asked first still got questions: a fault that an agent was not sure about waited for a yes, and came up in chat after chat. The same happened to work they had asked for themselves, when the agent
only noticed at the end that it was noted nowhere.

ostrenkiy asked for the best ideas to be built and tried, each on its own. The details were chosen by Claude and are easy to change. Where `ask_first` is off for tasks and a list is chosen:

- **What the person asked for goes onto the list,** also from the look back. It did so already when it was noted during the work.
- **A fault in doubt is said once in the answer and not kept.** This replaces "in doubt it waits" in [the setting decides about a fault](2026-12-28-the-setting-decides-about-a-fault.md). The price: if the person doesn't
  react, it is gone.
- **An idea still waits for a yes,** as before.

With `ask_first` on, or without a list, nothing changes here.

Everywhere, an agent asks only what blocks its work and only the person can answer, with one suggestion. Otherwise it chooses what is easy to undo and says so. What can't be undone, costs money or reaches other people is still asked.
