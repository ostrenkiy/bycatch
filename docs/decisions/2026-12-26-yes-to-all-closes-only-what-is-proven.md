# "Yes to all" closes only what is proven

2026-12-26 · Owner: ostrenkiy

A person who says "yes to all" to a clean-up has rarely looked at each task. The owner decided: closings that neither the code nor a
decision proves get a question of their own, and "yes to all" does not close them (issue 347).

The details were chosen by Claude and can be changed later:

- **`"proof"` has a fourth word, `none`:** nothing shows that the tasks are over, and the agent finds that nobody needs them, such as old
  requests for help. The message says "Nothing proves that it is over."
- **"All" leaves out every closing with `comment` or `none`,** and the message names those numbers. A yes to the number closes them.
- **Bycatch does the counting:** `--yes all` and `--yes "all but 3"` go to the command as the person said them.
- Where a clean-up has a single change, a yes is about that one, so nothing is left out.

**What this does not do.** Bycatch cannot see whether the agent's word is true. An agent that calls a guess `code` still gets it closed.
It builds on [the mark for what rests on a comment](2026-12-25-a-clean-up-says-what-rests-on-a-comment.md).
