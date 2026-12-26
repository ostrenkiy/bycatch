---
name: setup
description: Sets Bycatch up on this computer, so that what sessions leave behind is kept and sorted in the projects they choose. Use when a person runs /bycatch:setup, or asks to set up, switch on or start using Bycatch where its plugin is installed.
allowed-tools: Bash(bycatch setup), Bash(bycatch setup --tasks *), Bash(bycatch setup --decisions *), Bash(bycatch homes *)
---

# Set Bycatch up on this computer

If it works in other projects already and the person wants it in this one too, only step 3 is left.

1. Ask the person two things in one message:
   - Where should tasks and ideas go once they are sorted? Offer what you see in use here: an issue
     tracker or a wiki that you reach with a connector, the issues of the site that hosts the
     repositories, files in each project. Offer "ask me in each project" too.
   - In which projects should Bycatch work? Suggest only this one to begin with. Others can follow, or all.
     Say that it stays silent everywhere else, and that nothing is written into a repository.
2. Run `bycatch setup --tasks HOME` with the answer, such as "Linear, team Web". If they also
   said where decisions go, run `bycatch setup --decisions HOME` too. For "ask me in each project"
   it is `bycatch setup` alone. Record nothing that the person did not say.
3. Switch it on where they said, and nowhere else: `bycatch setup --here` in this project. For others
   `bycatch setup --projects` lists them, and `bycatch setup --let-in PATH` takes those they named. Only if
   they want it in every project, later ones too: `bycatch setup --everywhere on`.
4. If they named a home, try it at once in a repository: `bycatch homes --test` says how.
5. Tell them in three lines at most: in which projects it works from the next session on, and that "Use
   Bycatch here" switches it on in another; tasks and ideas wait for their yes before they leave the computer, and `bycatch setup --remove` takes
   everything out. If a home was tried, say whether it works and which site it reached.

A repository that has a file `.bycatch.rules.toml` keeps its own homes. If the person wants homes for one
repository alone, `bycatch setup --here --tasks HOME` in it keeps them on this computer, and
`bycatch init` writes them into files that a team shares.

If the command cannot be found, the installed plugin is the one without the program:
Bycatch then has to be installed on the computer as well.
