# A finished change gets one second look, if the project wants it

2026-12-26 · Owner: ostrenkiy

Who has just written a change overlooks what a fresh reader sees. Claude Code and Codex can both review a change, but only when somebody asks, and
what they find stays in the chat (issue 352).

Decided by ostrenkiy on 26 December 2026: build it small, and off at first. Bycatch asks for the review that the agent's own tool has, once for each
finished branch.

Chosen by Claude while building it, not yet confirmed:

- **No reviewer of our own.** The tools have one, and people keep it as they set it up. Bycatch adds when it runs, that it runs once, and that older faults are kept.
- **What the change broke is repaired at once and never becomes a note.** It belongs to the task. Older faults are noted, five at most, so that a look does not
  flood the inbox.
- **Finished means pushed.** A commit alone can be the first of many. Where there is no remote, a commit on the main branch counts.
- **At least 20 changed lines of code.** The number is a guess. Texts don't count.
- **Claude's review runs at the level `medium` and shows faults from before the change too.** Without a level it takes the one that was typed last, which can be the
  dearest. Newer models hide older faults by default.
- **The setting is a comment in the preset.** An older Bycatch refuses a file with a key it does not know, and a new project should not start with one that it doesn't use.
- **git is asked, which the hooks did not do before.** Only after a turn that pushed or committed, and only where the setting is on. It fetches nothing and starts no program that the settings of the
  repository name.

One sentence in the instructions of a project can ask for the same review. Whether this does better than such a sentence is not known yet. If it does not, it goes again.
