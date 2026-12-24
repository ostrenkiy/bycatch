# How a folder became a home

2026-12-24 · Owner: ostrenkiy

Build notes of issue 14. The decision is in
[its own file](2026-12-24-what-is-kept-in-markdown-gets-a-file-of-its-own.md); these choices were made by
the agent that built it.

- **A folder is a `path` that ends in a slash**, `docs/decisions/`. No new key: the setting keeps its
  meaning, where entries go. An older tq refuses such a path, and with it the whole rules file, so tq is
  updated on every computer before a repository switches.
- **`files` now means a folder** for tasks, ideas and decisions. Only a repository that chooses homes
  after this gets it. A project that has a `DECISIONS.md` is still advised to go on with that file.
- **A fact still goes to the document on its subject**, because a pile of loose facts is what tq is
  there to prevent. `--to docs/notes/` gives a fact a file of its own in a folder that exists, and a
  person can choose a folder for all of them. Two facts added to one section of a document in two
  branches still clash.
- **The name is the day and the title.** Numbers, as in many decision records, would be taken twice by
  two branches. The same title on the same day in two branches gives the same name and does clash: that
  is as a rule one thing noted twice.
- **No list of the entries is written**, because a shared list would clash as the shared file did. The
  folder is the list, by day.
- **The pointer is the path without a line**, so it does not go stale when something is added above.
- **An existing folder of decision records** such as `docs/adr` is still left to the agent, since its
  files have a form of their own.
- **This repository's hand-written build notes move too.** Of the 10 clashes in `DECISIONS.md`, 8 were in
  those sections and 2 between entries that tq filed. `DECISIONS.md` was not split up: links lead to its
  sections.
- **The line in this repository's `.tq.rules.toml` changes in a pull request of its own**, to be merged
  once the new tq is installed on every computer that works on it.
