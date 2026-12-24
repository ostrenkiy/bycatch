# Changelog

What changed for people who use tq, newest first. A release takes its notes from here: the section
has to be there before the version is tagged.

## Unreleased

- When Codex keeps a command of tq in its sandbox, the error says how to go on.
- The guide has a part for agents, so that Claude Code or Codex can install tq and set it up for you.
- The installer for Windows says what is left to do when it may not change the PATH.

## v0.1.0 (2026-12-24)

The first version meant for people other than its author.

- tq comes with Homebrew on macOS and Linux and with Scoop on Windows, or as a file with an installer.
  Go is no longer needed.
- Codex asks a session to sort what it noted at the end of a turn, as Claude Code does, and its hooks work
  on Windows. If you set up a repository before, run `tq init --remove` and `tq init` again.
- A guide for the first ten minutes: [getting started](docs/getting-started.md).
