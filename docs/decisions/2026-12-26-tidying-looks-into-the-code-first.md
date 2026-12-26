# Tidying looks into the code first

2026-12-26 · Owner: ostrenkiy

Agents that sorted notes, cleaned up a list of tasks or said how healthy it is judged mostly by the wording. Some filed work as a new task that the code had
done already, or wanted to close a task because it was old. The clean-up guide says better, but agents opened `bycatch groom --help` and took that page for all
there is. Asked how healthy a list is, they did not run `bycatch health`. The owner chose to repair this.

The details were chosen by Claude and can be changed later:

- **The skill says to look into the code before a task is filed.** What is done already is closed with `sort --done`. `bycatch sort` says so below its list too.
- **The help page of `groom` ends with the guide,** for an agent in a repository that is set up. A person at a terminal still gets the short page. With `--json`
  the page stays as it was.
- **The guide says that age is no proof,** as it says of a comment. A task that nothing shows to be over stays.
- **The skill names `bycatch health` for the question how healthy the tasks are.** Below its result the check says what its rules can't see: work that is done, the
  same work in other words, work begun and left without a status.
- **`bycatch health` is still not allowed without a prompt.** It can be pointed at any folder, and what a session may read stays with the person's own rules.
- **The skill may have 47 lines in place of 45,** so that nothing else had to go.
