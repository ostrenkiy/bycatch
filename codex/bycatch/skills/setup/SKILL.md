---
name: setup
description: Sets Bycatch up on this computer, so that what sessions leave behind is kept and sorted in the projects they choose. Use when a person picks this skill, or asks to set up, switch on or start using Bycatch where its plugin is installed.
---

# Set Bycatch up on this computer

If it works in other projects already and the person wants it in this one too, only step 3 is left.

1. Ask the person two things in one message:
   - Where should tasks and ideas go once they are sorted? Offer what you see in use here: an issue
     tracker or a wiki that you reach with a connector, the issues of the site that hosts the
     repositories, files in each project. Offer "ask me in each project" too.
   - In which projects should Bycatch work? Suggest only this one to begin with. Others can follow, or all.
     Say that it stays silent everywhere else, and that nothing is written into a repository.
2. Look if the program is here: `bycatch version`, or the file `.local/bin/bycatch` in the person's
   home folder. If not, fetch it with the line below. Say first what it does: it downloads Bycatch, checks
   it, puts it into `.local/bin` and writes hooks and permissions into their settings. It needs the
   network and writes outside this folder, so ask to run it outside the sandbox.
   - macOS, Linux: `curl -fsSL https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.sh | sh -s -- --tasks HOME`
   - Windows: `& ([scriptblock]::Create((irm https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.ps1))) --tasks HOME`
   If the program is here, `bycatch setup --tasks HOME` is enough. HOME is the answer, such as
   "Linear, team Web", in quotes. For "ask me in each project" leave `--tasks HOME` out. If they also said where
   decisions go, run `bycatch setup --decisions HOME` too. Record nothing that the person did not say.
3. Switch it on where they said, and nowhere else: `bycatch setup --here` in this project. For others
   `bycatch setup --projects` lists them, and `bycatch setup --let-in PATH` takes those they named. Only if
   they want it in every project, later ones too: `bycatch setup --everywhere on`.
4. If they named a home, try it at once in a repository: `bycatch homes --test` says how.
5. Tell them in three lines at most: in which projects it works from the next session on, and that "Use
   Bycatch here" switches it on in another; tasks and ideas wait for their yes before they leave the computer, and `bycatch setup --remove` takes
   everything out. If a home was tried, say whether it works and which site it reached. Codex runs no hook of
   Bycatch before they trust it: in the Codex app under Settings, Hooks, "Trust all"; in a terminal Codex asks when it starts.

A repository that has a file `.bycatch.rules.toml` keeps its own homes. If the person wants homes for one
repository alone, `bycatch setup --here --tasks HOME` in it keeps them on this computer, and
`bycatch init` writes them into files that a team shares.
