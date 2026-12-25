---
name: setup
description: Sets Bycatch up in the repository at hand, so that what sessions leave behind is kept and sorted there. Use when a person runs /bycatch:setup, or asks to set up, switch on or start using Bycatch in a project where its plugin is installed.
allowed-tools: Bash(bycatch init *)
---

# Set Bycatch up in this repository

1. At the top of the repository run `bycatch init --only project --loop`. It writes two small
   files and prints, for each kind of item, where it could go here and how well that fits.
2. Ask the person **one** question: may the items go where the advice says? Name the places in
   a line or two, and offer "decide later" too. A tool that you reach with a connector of your
   own, such as an issue tracker or a wiki, is a place as well; the command cannot see it.
3. Record the answer with `bycatch init --home`, once for each kind, as the output shows it.
   Record nothing that the person did not say. What they leave open waits in the inbox.
4. Tell them in three lines at most: it works from the next message on, the two files should be
   committed, and Claude Code asks before it runs a `bycatch` command. Whoever wants no such
   prompt for noting adds `Bash(bycatch add *)` to `permissions.allow` in their own settings.
   Change these settings only if they ask you to.

If the command cannot be found, the installed plugin is the one without the program:
Bycatch then has to be installed on the computer as well.
