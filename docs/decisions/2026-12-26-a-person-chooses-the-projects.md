# A person chooses the projects Bycatch works in

2026-12-26 · Owner: ostrenkiy

`bycatch setup` switched Bycatch on in every Git repository of a computer. The owner asked for a choice of projects: people try it on a pet
project first and take it to work later. They agreed that the setup asks once where it works, only in projects I pick or in all, and that no
project is asked about by itself. This replaces "every repository" in
[one setup for a whole computer](2026-12-25-one-setup-for-a-whole-computer.md).

How it is done was chosen by Claude and can be changed:

- **Enter means "only in projects I pick".** That is the smaller step, and going further takes one answer.
- **One question later, a single time.** Silence has a price: people forget to add their second project. So the first project asks whether they want
  it in the others too, after three notes went home from there. Three is a guess. Whoever picked a second project already is not
  asked, and neither is a machine in a cloud. It counts as asked when the agent was told to ask, so it can get lost, but the agent is told only once. It
  is told with the text for its last message. Told at the start of a session, it put the question twice in one of two chats on a Mac: in its answer, and
  in the message after the look back.
- **One rule with and without a server.** The yes for each repository, which a server already asked for, is the choice. There is no
  second list.
- **In a repository nobody chose the hooks say nothing,** and `bycatch add` refuses and keeps nothing. It tells an agent to leave it at that. A
  repository that was taken out is treated the same: a no is not brought up in every session.
- **An update silences nobody.** A computer that was set up before goes on working everywhere. Turning that off keeps every repository that
  has notes or a yes.
- **A repository with our files in it has chosen for itself,** as before: a team committed them. With a server it still asks for the yes.
- **For a machine in a cloud the list of addresses is the choice** (`setup --trust`).
- **The hooks, the skill and the permissions stay in the user's own settings.** Putting them into each repository would leave the trace that
  this avoids. The price: an agent can see in any project that the skill exists.
- **What Codex reads in every session (`~/.codex/AGENTS.md`) says to ignore Bycatch where no list of leftovers came.** So with hooks that are not
  trusted yet, nothing reminds anybody there. `bycatch check` and the setup say that they need trust.
