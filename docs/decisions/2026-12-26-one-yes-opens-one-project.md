# One yes opens one project for a look back

2026-12-26 · Owner: ostrenkiy

A look back runs a command for the list, one for the guide and one for each part of the old chats. Each was another command line, so an app that
asks before commands could ask about eight times. Nobody reads the eighth question. ostrenkiy chose on 2026-12-26 that **one yes for the chosen project covers all
reading in it.**

How it is built was chosen by Claude and can be changed:

- **The yes stands where the private text begins.** `lookback PROJECT` keeps asking. It opens this project to this session, in place of the one before.
- **The parts run without a question, and take no project.** `lookback --part N` reads what is open. It refuses a project, days or a time beside it, so
  the command that needs no question can't choose what is read.
- **Four hours.** A look back takes minutes. Who goes on the next day is asked again.
- **The list runs without a question too.** It shows names of projects and counts, and nothing of what was said. The agent does see the names of all projects then.
- **Only `setup` allows this,** in the person's own settings. `init` does not: its files belong to everybody who opens the repository.
- **A yes that lies in a repository does not count.** A repository can point to a data directory of its own.

This is no lock. Who allows every command of Bycatch, or all commands, is not asked at all. An agent that may read any file can read the records without Bycatch.
Codex asks when a command has to leave its sandbox: opening a project writes a file, so there the question comes with it. That was not tried in a real session.
