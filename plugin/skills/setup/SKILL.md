---
name: setup
description: Sets Bycatch up on this computer, so that what sessions leave behind is kept and sorted in every repository. Use when a person runs /bycatch:setup, or asks to set up, switch on or start using Bycatch where its plugin is installed.
allowed-tools: Bash(bycatch setup), Bash(bycatch setup --tasks *), Bash(bycatch setup --decisions *), Bash(bycatch homes *)
---

# Set Bycatch up on this computer

1. Ask the person **one** question: where should tasks and ideas go once they are sorted? Offer what
   you see in use here: an issue tracker or a wiki that you reach with a connector, the issues of
   the site that hosts the repositories, files in each project. Offer "ask me in each project" too. Say with it
   that the setup writes into their own settings and into no repository.
2. Run `bycatch setup --tasks HOME` with the answer, such as "Linear, team Web". If they also
   said where decisions go, run `bycatch setup --decisions HOME` too. For "ask me in each project"
   it is `bycatch setup` alone. Record nothing that the person did not say.
3. If they named a home, try it at once in a repository: `bycatch homes --test` says how.
4. Tell them in three lines at most: it works in every Git repository from the next session on, tasks
   and ideas wait for their yes before they leave the computer, and `bycatch setup --remove` takes
   everything out. If a home was tried, say whether it works and which site it reached.

A repository that has a file `.bycatch.rules.toml` keeps its own homes. If the person wants homes for one
repository alone, `bycatch setup --here --tasks HOME` in it keeps them on this computer, and
`bycatch init` writes them into files that a team shares.

If the command cannot be found, the installed plugin is the one without the program:
Bycatch then has to be installed on the computer as well.
