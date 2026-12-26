# A cloud session proposes, and the person decides

2026-12-26 · Owner: ostrenkiy

The owner chose one plugin and one connector for Claude in the cloud, instead of a script, an address and a key (issue 303). A trial on this day
showed that a plugin added at claude.ai reaches a thread of a project with its hook at the start, its skill and its connector. So the connector gets three
more tools. This widens [an app gets three things](2026-12-25-an-app-gets-three-things-and-a-yes-to-what-was-shown.md). The owner chose on the same day
that a session may close by itself what is solved or written down. The rest was chosen by the agent that built it.

**What a session may do without the person's yes**

- **Note** something in a repository that has an inbox.
- **Prepare** a note, so that it waits for the yes. Nothing is filed by that.
- **Close a note as solved,** with a commit, a file or an address that shows it, as an agent on a computer may. The session is told to name it to the person.
- **Record that a decision or a fact was written down,** with its place. Tasks and ideas need the yes first, whatever the repository's own rules say, because the server can't see them.
- What it closes is kept for 14 days.

**What it may not do**

- **Say yes, drop a note or answer a question.** That stays with `answer_note`, which passes on the person's words. The limit is the old one: a tricked model can
  send a yes that nobody gave.
- **File anything through the server.** The server has no access to a tracker or a repository. The session files with its own tools and tells the server where. The server takes its word for it.
- **Start an inbox by itself.** A repository gets one only by `use_here`, which is for the person's "Use Bycatch here". In all others the session says nothing, as on a computer where
  [a person chooses the projects](2026-12-26-a-person-chooses-the-projects.md). An account can have 200 projects at most.

**How it is built**

- **One address for chats and sessions.** A connector belongs to the whole Claude account, so a second address would not keep the wider tools away from a chat. They say that they are for a session in a repository.
- **The session names the repository by the address of its remote,** and the server makes the same name of it as the program does. So notes from a computer and from the cloud meet. A repository without a remote has no inbox there.
  Where the repository has a project file, the session gives the name in it too, and that name counts, as on a computer. The first real session found this missing: the notes of this repository
  lie under the name in its file. A computer asks for a yes before a repository gets an inbox on a server by such a name. Here nobody is asked: a session with the connector can read all notes of the
  account anyway, so a foreign repository gains nothing by naming one. It is not shown the names of the others.
- **One hook, at the start, and none at the end of a turn.** It is a shell script that writes nothing. It says which tool to call, because hooks cannot call a connector when a session starts, and what to do before the last message.
  A question at the end was built and taken out on the same day. In the first real session it told the agent to look back and to end without a word if there was nothing. The agent did,
  Claude Code asked it for a visible answer, and it wrote the whole answer again. In a thread of a Claude project the question never came (issue 306).
  The price: a long session that forgets to look back is not reminded. On a person's own computer the script is silent, and so it is where the program and the address of its server are on the machine. The key is no sign: a proxy can hold it.
- **The plugin is listed nowhere while the service is by invitation.** It is made for an address (`gen cloud`), and the address is not in the repository's files for it.
