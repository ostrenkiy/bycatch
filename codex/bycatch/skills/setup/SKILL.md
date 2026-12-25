---
name: setup
description: Sets Bycatch up on this computer, so that what sessions leave behind is kept and sorted in every repository. Use when a person picks this skill, or asks to set up, switch on or start using Bycatch where its plugin is installed.
---

# Set Bycatch up on this computer

1. Ask the person **one** question: where should tasks and ideas go once they are sorted? Offer what
   you see in use here: an issue tracker or a wiki that you reach with a connector, the issues of
   the site that hosts the repositories, files in each project. Offer "ask me in each project" too. Say with it
   that the setup writes into their own settings and into no repository.
2. Look if the program is here: `bycatch version`, or the file `.local/bin/bycatch` in the person's
   home folder. If not, fetch it with the line below. Say first what it does: it downloads Bycatch, checks
   it, puts it into `.local/bin` and writes hooks and permissions into their settings. It needs the
   network and writes outside this folder, so ask to run it outside the sandbox.
   - macOS, Linux: `curl -fsSL https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.sh | sh -s -- --tasks HOME`
   - Windows: `& ([scriptblock]::Create((irm https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/install.ps1))) --tasks HOME`
   If the program is here, `bycatch setup --tasks HOME` is enough. HOME is the answer, such as
   "Linear, team Web", in quotes. For "ask me in each project" leave `--tasks HOME` out. If they also said where
   decisions go, run `bycatch setup --decisions HOME` too. Record nothing that the person did not say.
3. If they named a home, try it at once in a repository: `bycatch homes --test` says how.
4. Tell them in three lines at most: it works in every Git repository from the next session on, tasks
   and ideas wait for their yes before they leave the computer, and `bycatch setup --remove` takes
   everything out. If a home was tried, say whether it works and which site it reached. Codex runs no hook of
   Bycatch before they trust it: in the Codex app under Settings, Hooks, "Trust all"; in a terminal Codex asks when it starts.

A repository that has a file `.bycatch.rules.toml` keeps its own homes. If the person wants homes for one
repository alone, `bycatch setup --here --tasks HOME` in it keeps them on this computer, and
`bycatch init` writes them into files that a team shares.
