# Security

**Please report a security hole in private**, not in a discussion: on GitHub, open the
[Security tab](https://github.com/ostrenkiy/tq/security) of this repository and choose "Report a
vulnerability". Say which version (`tq version`), which system, and how to repeat it.

One person maintains tq, so an answer can take some days. Fixes go into the newest version only; tq is
still at 0.x, and older versions get none.

## What counts

tq runs inside coding agents and reads files of repositories that may come from somebody else. These are
holes, for example:

- a repository that reads or changes the inbox of another one, or makes tq send something without the
  person's choice
- text in a note, a title or an issue that reaches the terminal or the agent in a form that hides what it is
- a key or a webhook address that shows up in output, in a log or in a file
- a request to a server that gets by without a valid key, or reaches a project the key is not for

What tq knowingly does not protect against is in the [security notes](docs/tracker.md#security-notes) and
in [PROBLEMS.md](PROBLEMS.md). An agent that was told to go around tq can read the inbox file directly,
for example.
