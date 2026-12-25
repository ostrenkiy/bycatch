# No permission rules for PowerShell

Decided 2026-12-25, issue 197.

On Windows Claude Code prefers its PowerShell tool, and a rule for `Bash` says nothing there. So an agent there
meets a prompt for each `bycatch` command, or a refusal where nobody can say yes. The same rules for
`PowerShell` were built and worked: the harmless commands ran, and a send still asked.

They are not in Bycatch, because they open what somebody closed. Who forbids something in Bash, such as
`git push`, gets the PowerShell tool switched off by Claude Code, so that it is not done there instead. **Any**
PowerShell rule switches it on again, an allow rule too. Tried on Windows with Claude Code 2.1.358:

| Rules | PowerShell tool |
| --- | --- |
| none | on |
| Bash deny | off |
| Bash deny, and an allow or a deny for PowerShell | on |
| our allow in one file, the Bash deny in another | on |

With a Bash deny for `git status` and our allow, `git status` was denied in Bash and ran in PowerShell without a
question. To look for a deny first is not enough: it can come later, or lie in settings that Bycatch does not see.

- **Bycatch writes no rule for PowerShell, neither allow nor deny.** A test guards that, and no text advises one.
- **The brief at the start of a session says to use the Bash tool** where there is one, on Windows and in Claude
  Code only. Without Git for Windows there is no Bash tool, and each command asks.
  Not shown yet is whether it helps: in eight sessions there (Sonnet 5.6) the agent used Bash with the line and
  without it. So issue 197 stays open until a session that would choose PowerShell shows a difference.
- **The hook on a file runs after PowerShell commands too.** That is a hook and no permission rule.
- **Later, perhaps:** a hook that allows exactly our harmless commands. Whether it leaves the tool switched off has
  to be tried first.

When you try this again: `claude -p` leaves out the allow rules of a folder that nobody has trusted. Give them with
`--settings`, or the test shows nothing.
