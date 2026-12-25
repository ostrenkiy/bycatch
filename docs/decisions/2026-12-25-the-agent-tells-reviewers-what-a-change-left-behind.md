# The agent tells reviewers what a change left behind

2026-12-25 · Owner: ostrenkiy

ostrenkiy decided on 2026-12-25 that a comment on a pull request says what was noticed and not done (issue 135): one for each
change, updated and never repeated, none when there is nothing, only with entries that the readers can see, and off
until a project switches it on. The same day they decided to remove Bycatch's own connection to GitHub. So the person's
agent writes the comment.

Chosen by Claude while building it, not yet confirmed:

- **`left_behind` under `[links]`: `off`, `repository` or `all`.** Off in the preset as well, because strangers may
  read it. `repository` can be judged by the address alone. `all` is the word of a person that whoever reads
  the changes also reads Linear, Notion or whatever the homes are; Bycatch cannot see that.
- **Only the rules file in the repository counts.** With the setup of a whole computer, one line would otherwise make a person's
  agent write on the changes of every project they work in.
- **A command that only reads, `prime --change`,** says what may be named and how the comment looks. The rules for it are not
  in the skill: they matter only where the setting is on, and the skill is full.
- **Knowledge is not listed.** A decision or a rule is not "not done", and in a file it is part of the change.
- **The agent takes the title from the entry.** The inbox has let go of it by then, which is also the best guard against
  something private getting out.
- **No check that the comment was written.** Bycatch would need a connection to the place of the code for that.
- **This repository does not switch it on** before its trial ends, about 5 January 2027.

## What was tried

Ten fresh Claude Code sessions on Windows (Opus and Sonnet) in a made-up shop with a made-up `gh`. Three sessions each worked on
the same pull request: one comment came out, and the second and third took out what they had fixed. A private note and
an entry in a tracker that the readers cannot see were on the same branch, and neither got onto the pull request.
With the setting off nobody wrote anything, and a change without leftovers got no comment. Not tried: the real GitHub, GitLab,
a colleague with an inbox of their own, Codex.
