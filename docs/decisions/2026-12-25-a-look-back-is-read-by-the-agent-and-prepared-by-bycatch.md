# A look back is read by the agent and prepared by Bycatch

2026-12-25 · Owner: ostrenkiy

ostrenkiy chose the look back on 2026-12-25 (issue 128), tried it by hand first and kept six of ten findings, where
five were the bar. What the trial showed is the base of the build:

- **The agent reads one project nearly in full.** A search for words had found about three of the ten. So no part is
  left out by a search, and the program only prepares the text.
- **The person sees the projects and the cost first,** and chooses. The program counts on the computer; nothing of what
  was said is printed before that.
- **The findings come into the chat,** where the person answers with "keep 1, 2 and 5". The owner works with notes
  there and not in a view of its own.

Chosen by Claude while building it, not yet confirmed:

- **The command is `bycatch lookback`.** It is not on the main help screen, which is full.
- **It is not allowed without a question** in Claude Code and Codex, unlike the everyday commands, because it opens the
  conversations of every project on the computer. The guide tells the agent to say that the person can allow it.
  Changed on 2026-12-26: [one yes opens one project](2026-12-26-one-yes-opens-one-project.md).
- **The newest conversation comes first.** Whoever stops early has read what is freshest, and has seen what was done
  before reading that somebody wanted it.
- **The session that asks is left out.** Its words are in front of the agent already.
- **Hiding goes by the look of a text** and rather takes too much, such as a checksum. A secret that was recognised once
  is hidden in the whole project. A sentence such as "the password for the staging shop is X" or "the magic word is X" hides X,
  also where X is an ordinary word. **An ordinary word that nothing around it gives away gets through,** and so does such
  a word where it stands alone in a later message. No rule by form can close that, so the guide forbids to show one.
- **A worktree counts for its repository,** also when it is deleted, as long as it lay inside. One that lay beside its
  repository and is gone shows up as a project of its own.
- **A kept finding is noted with its old day and conversation,** by `add --noticed DAY --session ID`, and without the
  branch of now, which is not where it was noticed. In a project that keeps no such facts, both go under the reason.
- **Up to 100,000 tokens one session reads alone.** For more, the guide advises helpers. The number is a guess.
  Added on 2026-12-26, after a made-up month of 88 conversations and 440,000 tokens was prepared (no agent has read it yet): each helper also returns what was finished,
  turned down or taken back, because one helper reads the old wish and another the later "leave it". Several projects are
  done one after the other, because opening one closes the one before, for helpers too. What is found beyond ten is
  counted and offered, not dropped in silence.

Read from the source of Codex and not seen in a real record: that a subagent's session names its parent as its source.
Known from use and not seen in a real record either: how Claude Code writes down what a person types while it works.
Records are read here only with made-up content.
