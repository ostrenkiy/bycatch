# An app gets three things, and a yes counts for what was shown

2026-12-25 · Owner: ostrenkiy

The owner wants Bycatch inside the Claude app and ChatGPT (issue 134), and chose one address for both, `/mcp`
([one service for everybody](2026-12-25-one-service-for-everybody-with-a-space-for-each-person.md)). This is how it is
built: `internal/connector`, `internal/account/app.go` and `internal/account/web/apps.go`. The agent that built it chose the following.

**What an app can do**

- **Three tools: show what is in the net, note something, answer one note.** Listing for work, preparing and sending home stay with
  the computers, where the project and its homes are. An app cannot make a new project, because no agent would ever look there.
- **Each tool says truthfully whether it only reads.** The apps go by that when they decide to ask the person. An answer is
  marked as able to destroy, since a no drops a note.
- **A yes is to what was shown.** An app gets the id of a note together with a fingerprint of its text, its home and
  its owner. If an agent changed any of it in the meantime, the answer is refused and the note has to be shown again.
  A note that waits for a yes is shown in full; only the reasons of the others are cut.
- **A yes with words is no yes.** "Yes, but only on phones" goes to the agent as an answer, and it prepares the note anew.
- **What came through an app says so:** "approved by ann, with the key of the app Claude". No other key can take
  such a name. The limit: a model in the app sends the yes, so a wrong or tricked model can send one that nobody gave. That is why the
  tool asks for one note at a time, the apps can ask before each, a dropped note can be brought back for 14 days, and
  nothing is filed by the server itself.
- **Texts of notes come as JSON, under a line that says that others wrote them.** Signs that hide text or turn it around are left
  out. That keeps the frame clear. It does not make a model safe from what a text says.

**How an app signs in**

- **OAuth as the MCP authorization page describes it:** PKCE, the name of the resource in each step, and the issuer in each answer. An app gets a
  token for one hour and one to renew it with, which changes each time. If a used one comes back after two minutes, somebody has a
  copy, and the app is disconnected. An app that is not used for 60 days is forgotten.
- **Only makers that this program knows are let in: Claude and ChatGPT,** by the document that each publishes at its own
  address. The page shows our name for them, never one that an app gives itself. Open registration of apps would let anybody show a
  convincing page with a name of their choice. Another app is one line in `appMakers` and a release.
- **No app that runs on the same computer is let in this way.** Any program there can open such a page and pass itself off as another.
  Computers have `bycatch login`, whose page says what is being connected.
- **A token of an app opens `/mcp` and nothing else, and a key of a computer does not open `/mcp`.** Both stand in the list on the
  account page and stop at once when taken back.
- **The answer goes back by a page that leads on, not by a redirect.** The pages allow forms to go to their own address only, and
  browsers apply that to the redirects after a form as well.

**The protocol**

- **Both of its forms are answered:** the one with a greeting (2025-03-26 to 2025-11-25) and the one without (2026-07-28). The apps change over at their own pace.
- **Nothing is remembered between requests, and there are no streams.** So a restart or an update of the server is not noticed.
- **It is written by hand,** about 300 lines without a new dependency. Of the protocol only four requests are needed.

Left: a try in the real apps once the service has an address, and whether to apply for OpenAI's directory, which is for the owner to decide.
