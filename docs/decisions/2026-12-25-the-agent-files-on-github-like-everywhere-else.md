# The agent files on GitHub, like everywhere else

2026-12-25 · Owner: ostrenkiy

ostrenkiy decided on 2026-12-25 to remove Bycatch's own GitHub integration, after a test on Claude Code and Codex (issue 208).
Thirty made-up notes were sent to GitHub Issues in each of three ways. So many of 30 arrived right:

| Model | Bycatch's own integration | the agent's connector | the agent with `gh` |
| --- | --- | --- | --- |
| Claude Opus 5.6 | 30 | 30 | 30 |
| Claude Sonnet 5.6 | 30 | 30 | 30 |
| Claude Haiku 5.5 | 30 | 19 | 22 |
| GPT-6.3-Astra | 30 | 29 | 30 |
| GPT-5.6-Sol | 21 | 24 | 27 |

- **Why:** the larger models do it as well by themselves. The integration was the only home with a program, sign-in, REST and GraphQL
  of its own, and made GitHub look like the default. Now every tracker works in the same way.
- **What it costs:** small models get more wrong, and ten notes cost $0.78 to $0.84 with Opus where they cost $0.44.
- **What was not tested:** large backlogs, and the list for the overview and the health check.

How it is done was chosen by Claude while building it, not yet confirmed:

- **Rules files stay as they are.** `home = "github-issues"` is read as the agent's, with its type, label and day. Nothing
  rewrites the file, so people who update at different times can share it.
- **`--online` answers that it is gone** and names what to do, and does not fail as an unknown flag.
- **In a repository of somebody else the agent asks before it files.** The integration looked up who owns it; the text now says so.
- **Where a rules file names a type or a day, the agent also gets the calls that set them.** In a trial on Windows with three Claude Code
  sessions every note arrived once, but no issue had its type: `gh` 2.93 has no option for it, and one agent gave a wrong reason.
