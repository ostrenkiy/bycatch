# One inbox for several computers and cloud sessions

Without this, every computer has an inbox of its own, and what a cloud session notes is gone with its
machine. With a server, all of them use one inbox: a note made anywhere is in the next brief
everywhere. If you work on one computer, you do not need it.

**Draft.** The server, the connection and the notes made offline are tested on one computer. The steps
for Fly.io and for a cloud session have not been tried yet.

You need:

- a machine that is always on and can be reached over `https://`
- tq on every computer that takes part, in a version that knows `tq serve --inbox`

## Before you start: who can read what

**Whoever has a key can read and change everything on that server**, the inbox and the old tracker of
every project. Give keys only to people you would show all of it. Use another server for others. Each
person and each cloud environment gets a key of its own, so that you can take one back.

The server holds the items and nothing else. It sends nothing to GitHub or any other tool, and needs
no access to your code. What a session reads from it was written by others: tq marks it as text, and
an agent can still be misled by what it reads.

## 1. Make the keys

One line for each person or environment, in a file `keys.txt` that you keep to yourself:

```sh
openssl rand -hex 32
```

## 2. Run the server

### On Fly.io

From a checkout of this repository, with [flyctl](https://fly.io/docs/flyctl/install/) installed and
signed in. Choose a name that nobody has yet, here `my-tq`.

```sh
fly apps create my-tq
fly volumes create tq_data --app my-tq --region fra --size 1
fly secrets set --app my-tq TQ_SERVE_TOKENS="KEY-ONE,KEY-TWO"
fly deploy --app my-tq --config deploy/fly/fly.toml --ha=false
```

It runs one small machine with 1 GB of disk, https included. That was $2.34 a month in December 2026
([prices](https://docs.fly.io/about/pricing)), and Fly.io's
[free plan](https://docs.fly.io/about/free-plan) covered $5 of use a month.

### On a machine of your own

```sh
tq serve --inbox --token-file keys.txt --data /var/lib/tq
```

It listens on `127.0.0.1:7878` and speaks plain http. Put a reverse proxy with https in front, and
have it send the `Host` of the address it forwards to. With [Caddy](https://caddyserver.com):

```
inbox.example.com {
	reverse_proxy 127.0.0.1:7878 {
		header_up Host {upstream_hostport}
	}
}
```

Let your system start both again after a restart.

### Check it

```sh
curl https://my-tq.fly.dev/healthz        # ok
```

## 3. Connect a computer

Set two variables for your user, not in a file of the repository:

```sh
export TQ_SERVER=https://my-tq.fly.dev    # in ~/.zshrc or ~/.bashrc
export TQ_TOKEN=KEY-ONE
```

```powershell
[Environment]::SetEnvironmentVariable("TQ_SERVER", "https://my-tq.fly.dev", "User")
[Environment]::SetEnvironmentVariable("TQ_TOKEN", "KEY-ONE", "User")
```

Restart Claude Code or Codex, so that they see the variables. In a repository with `.tq.rules.toml`:

```sh
tq sort                                   # the shared inbox, empty at first
```

**From then on every repository on that computer uses the server.** What lies in the inbox of the
computer stays there and is not moved. Sort it before you switch: with the variables unset, `tq sort`
shows it again.

## 4. Connect Claude's cloud sessions

In the settings of your [cloud environment](https://code.claude.com/docs/en/cloud-environments):

1. **Network secret:** the host `my-tq.fly.dev`, the header `Authorization`, the prefix `Bearer` and a
   key as the value. The key stays outside the machine, and the host is reachable with it.
2. **Environment variable:** `TQ_SERVER=https://my-tq.fly.dev`. Do not set `TQ_TOKEN`: everybody who
   uses the environment could read it.
3. **Setup script:** it installs tq, and tells the agent about it. Put in the version you want.

```sh
#!/bin/bash
v=vX.Y.Z
cd "$(mktemp -d)"
curl -fsSL "https://github.com/ostrenkiy/homebrew-tap/releases/download/$v/tq-$v-linux-amd64.tar.gz" | tar -xz &&
  TQ_INSTALL_DIR=/usr/local/bin sh tq-*/install.sh || true
mkdir -p ~/.claude
cat >> ~/.claude/CLAUDE.md <<'TEXT'
In a repository with a file .tq.rules.toml: run `tq prime` when you start. Note what is worth keeping
and has no home yet with `tq add "TITLE" --why "REASON"`. Before you stop, run `tq sort` and sort what
you noted.
TEXT
```

**Does tq remind the agent there?** A session that you start with one repository runs the hooks of
that repository, so it gets the brief and the question at the end of a turn. A thread of a Claude
project does [not run them](https://code.claude.com/docs/en/claude-projects). There the text above has
to do, and an agent can forget it. Its notes reach the inbox all the same, and the next session on a
computer shows them.

**Sending items home from there.** An entry in a file is safe once the session has committed and pushed
it. GitHub Issues work for the repositories of the session. For another tool the agent needs a
connector.

## When the server is away

`tq add` keeps the note on that machine and says so. The next tq command that gets through sends it. In
a cloud session the note is lost if the machine goes before that. The other commands say that the
server cannot be reached.

## Take a key back

Take it out of the list and start the server again: on Fly.io with `fly secrets set` and the keys that
stay, elsewhere in `keys.txt`. The others go on working.

## Backup and update

- **Fly.io** makes a snapshot of the disk every day and keeps it for five days.
- **Elsewhere,** stop the server, copy the data directory, start it again.
- **Update the server first**, then the computers. An older server refuses what it does not know, and
  says so. Make a copy before: a newer tq can change the format, and an older one cannot open that.

## Stop using it

Unset the two variables. The computer uses its own inbox again. What is on the server stays there until
you delete it.
