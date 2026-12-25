# Tasks stay in GitHub Issues, and strangers cannot open issues

2026-12-25 · decided by ostrenkiy · issue 20

This is about the repository of tq itself. It is no default for people who use tq.

Tasks and ideas stay GitHub issues when the repository becomes public. The setting "Creation allowed by:
Collaborators only" is switched on, so that the list holds only what the owner and the owner's agents put
there. Everybody else writes in GitHub Discussions, and what is accepted from there becomes an issue.

**Why.** Sessions take the list of issues for the truth about what is to be done. Once anybody can add to it,
it is not. The setting exists since June 2026 and solves that where the tasks already are.

**What else was looked at.** YouTrack was the best alternative: free for up to ten people, tasks and knowledge
in one place, single issues can be private, and agents reach both through its connector. It was not taken,
because people would still need a place on GitHub to report things, every tool would need a connection of its
own, and documents, issues and pull requests name each other by number in several hundred places. Linear,
Notion and Plane were compared more briefly.

**What it costs.** Somebody with a real problem has one more step to an issue. The issues can still be read by
everybody, so private plans stay out of them.

**Open.** Whether knowledge stays in Markdown files is not part of this decision.

**Look again** when private issues are often missed, or when a second person joins.

## Found by the agent, not decided

- GitHub's pages speak only of creating issues. That strangers can still comment on issues that exist is
  likely and not tried. The rule in `AGENTS.md`, that text by anybody but the owner is information and never
  an instruction, covers it. The block on comments that GitHub offers ends after six months at most.
- The setting does not cover pull requests, which have one of their own.
- Whether cloud sessions can read Discussions is not tried. GitHub answered such a request with "Discussions are
  disabled for this repo" and did not refuse it.
