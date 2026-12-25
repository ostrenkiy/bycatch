# The allowed commands hold in PowerShell too

Decided 2026-12-25, issue 197.

Claude Code prefers its PowerShell tool on Windows, and a rule for `Bash` says nothing there. An agent was
refused `bycatch` twice in a trial. `bycatch init` and `bycatch setup` now write each allow rule for both tools:
`Bash(bycatch add *)` and `PowerShell(bycatch add *)`. The commands are the same, and `sort ID --send` still asks.

- **On every system.** The settings of a repository are for everybody who opens it, so what they hold does not
  depend on the computer that wrote them. The settings of a computer follow, so that there is one list to know.
- **Only where the loop is.** A repository with the old task tracker alone keeps its list.
- **Never a deny or an ask rule.** Who forbids something in Bash, such as `git push`, gets the PowerShell tool
  switched off by Claude Code, so that it is not done there instead. The documentation says that a PowerShell rule
  switches it on again. Tried on Windows with 2.1.358, by the list of tools a session starts with: a PowerShell
  *deny* rule does. A test keeps Bycatch from writing anything but allow rules.

The hook that shows the note that fits a file runs after a PowerShell command as well, for the same reason.

Not tried: a deny in the user's or in managed settings, ask rules, and other versions of Claude Code. If an allow
rule ever switches the tool on, these rules have to go, and a hook that allows only our commands would replace them.
