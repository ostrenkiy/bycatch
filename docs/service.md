# A server for several people who sign in

`bycatch serve --accounts FILE` is one server for many people. Each signs in, has a space of their own, and
connects their computers without copying a key. If only you use the server, the simpler [server with keys](shared-inbox.md) is
enough. For a team it is not: there [everybody with a key reads every note](shared-inbox.md#one-inbox-for-one-person).

**Reviewed for security on 26 December 2026,** the code of v0.6.0 and a running service, by the agents that build it and by nobody
from outside ([what was tried](hosted-service.md#what-was-attacked)). No friend uses it yet.

## What it needs

- **Two names that lead to the machine,** one for people and one for programs and apps, such as `app.example` and `api.example`. A
  browser's sign-in counts only at the first, a key only at the second.
- **A reverse proxy with https** in front, for example Caddy. The program listens on `127.0.0.1:7878` for programs and on
  `127.0.0.1:7879` for people. The proxy sends the Host header of the address it forwards to, and sets
  `X-Forwarded-For` itself, because attempts are counted for each address.
- **A way out to `claude.ai` and `chatgpt.com`,** where the server reads what those apps say about themselves.
- **An OAuth app on GitHub** (Settings, Developer settings, OAuth Apps). Its callback address is
  `https://app.example/signin/github/callback`.
- **A file with the settings** that only the service can read:

```toml
people = "https://app.example"
programs = "https://api.example"
github_id = "the client id"
github_secret = "the client secret"
# people_addr = "127.0.0.1:7879"
```

The machine around it, with copies, a watcher and updates, is in [hosted-service.md](hosted-service.md).

## Running it

```sh
bycatch serve --accounts /etc/bycatch/service.toml --data /var/lib/bycatch
bycatch serve --invite octocat --data /var/lib/bycatch
```

Run both as the same user: files that root makes in the data directory lock the service out. An invitation holds for 30 days and
for one person. `GET /healthz` answers `ok` at both addresses.

The log has one line for each sign-in, key, export and refusal, with ids and the rough part of the address. It holds no
names and no text.

## Connecting a computer

```sh
bycatch login app.example
```

The browser opens and asks for a yes. From then on a repository uses the inbox of the account once a person
said yes to it on that computer: the agent asks, or `bycatch setup --here` in it says so.
`bycatch setup --projects` takes one yes for all of them. A new computer does everything in one run with `bycatch setup --login ADDRESS`.

A note goes there with its reason, the branch, the commit and the names of its files, and without the words of the chat
([what a note takes along](shared-inbox.md#before-you-start-who-can-read-what)). `bycatch login` says so when it connects.

`bycatch login` alone says where a computer is connected, and `bycatch logout` disconnects it. A session in a cloud has no
browser: make a key on the account page and set `BYCATCH_SERVER` and `BYCATCH_TOKEN` there.

When people are invited to the service, `signInAt` in `internal/cli/setup_account.go` gets the address of the page for people. From that release on
`bycatch setup` asks about an account by itself.

## Connecting the Claude app or ChatGPT

A chat gets three things: show what is in the net, note something, and pass on an answer. Three more tools are for a session that works in
a repository ([Claude in the cloud](#claude-in-the-cloud)). Add a connector of your own
there, with this address and no client id or secret:

```text
https://api.example/mcp
```

The app opens a page of this server, where you sign in and say yes. In Claude, connectors are added at
[claude.ai/customize/connectors](https://claude.ai/customize/connectors) and then work on the phone too. ChatGPT takes them on the web, with developer mode on, and its plan has to allow that.

**Tried so far:** Claude, with the connector added there: it signed in and showed the net, in a cloud session. Noting and answering
were tried only with Claude Code and in tests, and ChatGPT not at all.

A yes or a no is saved here. An agent files the note when it next works on that project on a computer. The note says
that the answer came with "the key of the app Claude". Other apps, and programs on a computer that want to sign in this way, are turned
away ([why](decisions/2026-12-25-an-app-gets-three-things-and-a-yes-to-what-was-shown.md)).

## Claude in the cloud

A cloud session of Claude Code, and a thread of a Claude project, can work with the notes of its repository without a setup script, a key or the program.
It takes one plugin on the Claude account. It is not listed anywhere yet. Whoever runs a service makes it for their own address:

```sh
go run ./internal/setup/gen -connector https://api.example/mcp -out DIR -version 0.1.0 cloud
```

Zip what is in DIR, add it at [claude.ai/customize/plugins](https://claude.ai/customize/plugins/yours) with "Upload plugin", open it there and connect it under Connectors.
From then on a new session looks whether the repository has an inbox in the account. If not, it says nothing. "Use Bycatch here" gives it one.

What such a session may do is in [this decision](decisions/2026-12-26-a-cloud-session-proposes-and-the-person-decides.md). On a machine that has the program and the address of its server,
the hook of the plugin is silent.

Claude asks for permission when a session uses a tool of the connector. A plugin can't give that permission. The person can: at
[claude.ai/customize/connectors](https://claude.ai/customize/connectors) they open the connector and choose "Always allow" for the read-only tools. The tools that change something can go on asking.

**Tried so far** (26 December 2026): the plugin in a new cloud session. It spoke at the start and showed the notes of the repository, and
"drop the one about the try" took a note out. Writing a new note and filing one were not tried there.

## Moving notes

`bycatch move` counts the notes of this computer, and after a person's yes `bycatch move --yes` takes them to the account, with their
numbers, answers and where they went. The other ways:

```sh
bycatch move --from server --yes                  # from the server in BYCATCH_SERVER, while that is still set
bycatch move --from ~/Downloads/export --to here  # back: an unpacked download, into this computer
```

A server does not say which projects it has, so this takes those that the computer knows. Name others: `bycatch move PROJECT --from server`.
Nothing is deleted at the place they came from, so a computer that logs out finds its old notes again. A repeat brings only what is new, and leaves what changed since then as it is in the account.

## What lies where

| In the data directory | What it is |
| --- | --- |
| `accounts.db` | accounts, spaces, invitations and the fingerprints of keys and of the tokens of apps |
| `SPACE/PROJECT/buffer.db` | the inbox of one project; `SPACE` is a random id |
| `.copy-asked` | made when a key was taken back, somebody signed out everywhere, or an account was deleted: make a copy now, then remove the file |

Everything to copy ends in `.db`. Copy it with SQLite (`VACUUM INTO`), never as files, and `accounts.db` last.

## Limits

A space can have 200 projects, 2,000 unsorted notes in each, and 200 MB. At a limit new notes are refused with the
reason, and reading and sorting go on. Programs and apps of one space can send 6,000 requests in ten minutes.

## Before an update

Copy the data directory, and let the new version open the copy:

```sh
bycatch serve --try --data /path/to/the/copy
```

It opens, reads and writes every file and ends with 0, or says what failed. It writes, so never name the directory in use.
