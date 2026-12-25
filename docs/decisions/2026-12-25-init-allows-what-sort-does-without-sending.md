# `bycatch init` allows what `sort` does without sending

2026-12-25 · Owner: ostrenkiy

ostrenkiy wants as few permission prompts as possible. In a repository set up with `bycatch init` the question at the end of a
turn brought up one, for `bycatch sort --ask` (issue 251).

Chosen by Claude while building it, not yet confirmed:

- **The same forms as `bycatch setup` allows:** the bare list, `--help`, and what begins with `--show`, `--ask`, `--done` or `--drop`.
  Each is refused beside `--send`, so nothing leaves the inbox by them.
- **In the shared settings of the repository too.** They hold for everybody who opens it. What such a command can do is
  take a note out of the list, and a dropped note can be brought back.
- **Sending one home still asks.** That can put a text where others read it.
- **A repository gets it with the next `bycatch init`,** not by itself.
