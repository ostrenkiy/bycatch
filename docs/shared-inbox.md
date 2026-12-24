# One inbox for several computers and cloud sessions

Without this, every computer has an inbox of its own, and what a cloud session notes is gone with its
machine. With a server, all of them use one inbox: a note made anywhere is in the next brief
everywhere. If you work on one computer, you do not need it.

**What was tried** on 2026-12-24: a server on DigitalOcean, a Windows computer, and a thread of a Claude
project in the cloud. A MacBook joined on 2026-12-25. Not tried yet: Codex, and a computer with Linux.

You need:

- a machine that is always on and can be reached over `https://`
- tq v0.3.0 or newer on the server and on every computer that takes part

## Before you start: who can read what

**A key opens every project of the server, or only those you name.** Whoever has it can read and change
everything there: the inbox and the old tracker. Each person and each cloud environment gets a key of
its own. Then you can take one back, and `tq sort B-7` says whose key a note came with.

The server holds the items and nothing else. It sends nothing to GitHub or any other tool, and needs
no access to your code. What a session reads from it was written by others: tq marks it as text, and
an agent can still be misled by what it reads.

## 1. A machine and a name

A small virtual machine is enough: tq and the proxy use less than 200 MB of memory. On DigitalOcean
the smallest one cost $4.00 a month in December 2026, and daily backups $1.20. A container service
without a lasting disk does not fit, because the inbox is a file.

- Take Ubuntu, and switch on daily backups.
- Let in ports 80 and 443 for everybody, and 22 (SSH) only for yourself.
- At whoever runs your domain, add a record of type `A`, such as `inbox.example.com`, with the address
  of the machine.

## 2. Run the server

On the machine, as root. Install Caddy, which gets the certificate for https and renews it:

```sh
apt update && apt install -y caddy
```

Put the Linux version of tq at `/usr/local/bin/tq`: the
[download](https://github.com/ostrenkiy/homebrew-tap/releases) has it. Then make a user, a folder and
the keys, one line for each person or environment:

```sh
useradd --system --shell /usr/sbin/nologin tq
install -d -m 750 -o root -g tq /etc/tq
for name in ana bob cloud; do echo "$name: $(openssl rand -hex 32)"; done > /etc/tq/keys
chown root:tq /etc/tq/keys && chmod 640 /etc/tq/keys
```

To let a key open some projects only, write them behind it, with blanks: `bob: KEY site shop`. The name
of a project is in its `.tq.toml`.

`/etc/systemd/system/tq.service`:

```ini
[Unit]
Description=tq shared inbox
After=network.target

[Service]
User=tq
Group=tq
ExecStart=/usr/local/bin/tq serve --inbox --token-file /etc/tq/keys --data /var/lib/tq
Restart=always
StateDirectory=tq
StateDirectoryMode=0700
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
```

`/etc/caddy/Caddyfile`:

```
inbox.example.com {
	reverse_proxy 127.0.0.1:7878 {
		header_up Host {upstream_hostport}
	}
}
```

Start both, and look from another computer:

```sh
systemctl daemon-reload && systemctl enable --now tq && systemctl restart caddy
curl https://inbox.example.com/healthz        # ok
```

## 3. Connect a computer

Set two variables for your user, not in a file of the repository:

```sh
export TQ_SERVER=https://inbox.example.com    # in ~/.zshrc or ~/.bashrc
export TQ_TOKEN=KEY
```

```powershell
[Environment]::SetEnvironmentVariable("TQ_SERVER", "https://inbox.example.com", "User")
[Environment]::SetEnvironmentVariable("TQ_TOKEN", "KEY", "User")
```

The Claude desktop app on a Mac does not reliably take what `~/.zshrc` exports. Put both variables into
the `env` part of `~/.claude/settings.json` as well, which every local session gets.

Quit Claude Code or Codex completely, so that they see the variables: closing the window is not enough,
the app goes on in the tray or the menu bar. A session that was open before still uses the inbox of the
computer. In a repository with `.tq.rules.toml`:

```sh
tq sort                                   # the shared inbox, empty at first
```

**From then on every repository on that computer uses the server.** What lies in the inbox of the
computer stays there and is not moved by itself: with the variables unset, `tq sort` shows it again.
Sort it before you switch. The items of **one** computer can also go to the server as they are, with
their numbers, dates and history, as long as the project has nothing on the server yet:

1. Update tq on both sides to the same version, and note nothing until the last step.
2. Copy `buffer.db` with SQLite's backup, not as a file. It lies in the folder of the project under
   `~/.local/share/tq` (on a Mac `~/Library/Application Support/tq`).
3. Stop tq on the server, put the copy at `/var/lib/tq/PROJECT/buffer.db`, owned by `tq`, delete a
   `buffer.db-wal` and `buffer.db-shm` beside it, and start tq again.

A second computer cannot do that, because both have a B-1.

**Trying a build of tq, or a script that runs it?** Set `TQ_SERVER` empty for it, besides a scratch
`TQ_DATA_DIR`. Otherwise it writes to the real inbox.

## 4. Connect Claude's cloud sessions

Make a [cloud environment](https://code.claude.com/docs/en/cloud-environments) of its own for this, and
use it only for sessions whose repositories you chose yourself: tq trusts every repository there. Your
other cloud sessions stay as they are.

1. At [claude.ai/code](https://claude.ai/code), start a new session, open the environment selector under
   the message box and choose **New environment**:
   - **Network access:** **Limited**, with **Allow package managers**, so that tq can be downloaded.
   - **Environment variables:** `TQ_SERVER=https://inbox.example.com`. Do not add `TQ_TOKEN`: everybody
     who uses the environment could read it.
   - **Setup script:** the content of [claude-cloud-setup.sh](../deploy/claude-cloud-setup.sh). It installs
     tq, sets up its reminders and tells the agent about it. There is no key in it.
2. Save it and open it again. Under **Network secrets**, add one of the type **Bearer** for the website
   `inbox.example.com`, with the header `Authorization`, the prefix `Bearer` and a key as the value. The
   key stays outside the machine, and the host can be reached with it.
3. Choose the environment for a session, or for a Claude project in its settings under **Environment**. It
   counts for new sessions and threads.

A new session then opens with what lies in the inbox, and at the end of a turn the agent is asked once
about what it noted. This works in the threads of a project too, although they
[do not run the hooks of a repository](https://code.claude.com/docs/en/claude-projects).

To use a newer tq, change the version and the checksum at the top of the script. To undo all this, choose
another environment and take the key back.

**Sending items home from there.** An entry in a file is safe once the session has committed and pushed
it. GitHub Issues work for the repositories of the session. For another tool the agent needs a
connector.

## When the server is away

`tq add` keeps the note on that machine and says so. The next tq command that gets through sends it. In
a cloud session the note is lost if the machine goes before that. The other commands say that the
server cannot be reached.

## Take a key back

Delete its line in `/etc/tq/keys` and run `systemctl restart tq`. The others go on working.

## Backup and update

- **Backup:** the daily backup of the machine holds everything. For a copy of your own, stop tq, copy
  `/var/lib/tq` and start it again.
- **Update the server first**, then the computers. An older server refuses what it does not know, and
  says so. Make a copy before: a newer tq can change the format, and an older one cannot open that.

## Stop using it

Unset the two variables. The computer uses its own inbox again. What is on the server stays there until
you delete it.
