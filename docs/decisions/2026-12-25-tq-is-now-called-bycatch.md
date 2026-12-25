# tq is now called Bycatch

2026-12-25 · Owner: ostrenkiy

Decided by ostrenkiy on 2026-12-25, before the repository goes public (issue 20): the product is called
**Bycatch**, because it keeps what an agent catches while it is after something else. `tq` is the name of
several other command line tools and is taken on npm, PyPI and crates.io.

- **In a sentence it is "Bycatch"**, with a capital. The logo and what people type are `bycatch`, all in lower
  case: the command, the package, the repository and the domain. Never "ByCatch".

How the rename was made, chosen by the agent that made it:

- **There is no short form of the command.** Mostly agents type it, and a second name would have to be
  allowed, documented and kept free of clashes everywhere.
- **What was set up as tq goes on working, and nothing is moved unasked.** The notes stay in the folder they
  are in, old files and variables are read where no new one is there, and `bycatch init` gives a repository
  the new names. Moving the notes at the first start was the other way. It would have left a tq that still
  runs on that computer with an empty inbox.
- **The past keeps its name:** older entries of the changelog, decisions and plans say `tq`.
- **The name of a project does not change**, such as `tq-d477` in this repository. The notes on a server are
  kept under it.
- **This repository's own set-up is brought over in a second step**, after the first Bycatch is installed where
  its sessions run. Until then they use the published tq, which does not find the new files.
