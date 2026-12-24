# One inbox for several computers and cloud sessions

Without this, every computer has an inbox of its own, and what a cloud session notes is gone with its
machine. With a server, all of them use one inbox: a note made anywhere is in the next brief
everywhere. If you work on one computer, you do not need it.

**What was tried** on 2026-12-24: a server on DigitalOcean, a Windows computer, and a thread of a Claude
project in the cloud. A MacBook joined on 2026-12-25. On the same day a fresh agent that had only an earlier version of this guide set up a server and a
computer with Linux on a test machine; where it got stuck, the guide was changed. Not tried yet: Codex,
neither on a computer nor in its cloud.

The quickest way is to let your agent do it. Tell Claude Code or Codex:

> Set up one tq inbox for my computers and Claude's cloud sessions. The guide is at
> https://github.com/ostrenkiy/tq/blob/main/docs/shared-inbox.md

## Who does what

**You** do what costs money or needs your sign-in:

1. Rent a small machine with Ubuntu, and let your agent in over SSH.
2. Point a domain name to it.
3. Restart Claude Code or Codex on each computer.
4. For cloud sessions: make the cloud environment, put the key into it and choose it. This needs a paid
   Claude plan.

**Your agent** can do the rest: the server, the keys, the settings of a computer, updates and backups.

**Agents:** ask first where the machine is and how you get in, which name it has, and which computers
and people take part. Get a yes before anything that costs money. Never print a key into the
conversation: write it from file to file, and tell the person which file to copy it from. Run each block
once; the one that makes the keys refuses to replace them.

tq has to be v0.3.0 or newer on the server and on every computer. If it is not on your computer yet,
start with [Getting started](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md): it
installs tq and sets a repository up with `tq init`. Commit and push the files that `tq init` makes, or a
cloud session does not see them.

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
- **No domain?** Buy one, or take a free name from a service for dynamic DNS. The server needs a name,
  because tq sends a key only over https. Which free service works well has not been tried.

## 2. Run the server

On the machine, as root. Install Caddy, which gets the certificate for https and renews it:

```sh
apt update && apt install -y caddy
```

Install tq. The same block updates it later; it stops when the download is not the published one:

```sh
v=v0.3.0                                      # the newest is at the address below
a=$(dpkg --print-architecture)                # amd64 or arm64
at=https://github.com/ostrenkiy/homebrew-tap/releases/download/$v
cd "$(mktemp -d)" &&
  curl -fsSLO "$at/tq-$v-linux-$a.tar.gz" && curl -fsSLO "$at/checksums.txt" &&
  sha256sum -c --ignore-missing checksums.txt && tar -xzf "tq-$v-linux-$a.tar.gz" &&
  install -m 755 "tq-$v-linux-$a/tq" /usr/local/bin/tq.new &&
  mv /usr/local/bin/tq.new /usr/local/bin/tq && tq version
```

Then make a user, a folder and the keys. Take a name for each computer or person, and one for the
cloud:

```sh
useradd --system --shell /usr/sbin/nologin tq
install -d -m 750 -o root -g tq /etc/tq
[ -e /etc/tq/keys ] || for name in laptop cloud; do
  echo "$name: $(openssl rand -hex 32)"
done > /etc/tq/keys
chown root:tq /etc/tq/keys && chmod 640 /etc/tq/keys
```

For another key later, add a line to the file and run `systemctl restart tq`.

To let a key open some projects only, write them behind it, with blanks: `bob: KEY site-300e shop-1f2c`.
The name of a project is the one in its `.tq.toml`, which is not always the name of the folder.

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

Get the key of this computer from the server into a file that only you can read, not onto the screen:

```sh
(umask 077; ssh root@inbox.example.com "sed -n 's/^laptop: *//p' /etc/tq/keys" > ~/.tq-key)
```

tq reads two variables, `TQ_SERVER` and `TQ_TOKEN`. Set them for your user, never in a file of a
repository.

**Windows:** user variables reach the apps and the terminal.

```powershell
[Environment]::SetEnvironmentVariable("TQ_SERVER", "https://inbox.example.com", "User")
[Environment]::SetEnvironmentVariable("TQ_TOKEN", (Get-Content "$HOME\.tq-key").Trim(), "User")
```

**Mac and Linux:** in two places. The first is for Claude Code, whichever way it is started: add both to
the `env` part of `~/.claude/settings.json`, and keep what else is in the file.

```json
{ "env": { "TQ_SERVER": "https://inbox.example.com", "TQ_TOKEN": "KEY" } }
```

The second is for your terminal and for Codex. Put these lines at the **top** of `~/.zshrc` or
`~/.bashrc`: on Ubuntu, what stands at the end of `~/.bashrc` does not reach every program.

```sh
export TQ_SERVER=https://inbox.example.com
export TQ_TOKEN="$(cat ~/.tq-key)"
```

Quit Claude Code or Codex completely, so that they see the variables: closing the window is not enough,
the app goes on in the tray or the menu bar.

**Without the variables tq says nothing and uses the inbox of the computer.** So look whether they
arrived. Let the agent run this in a new session, in a repository with `.tq.rules.toml`:

```sh
echo "$TQ_SERVER"                         # in PowerShell: echo $env:TQ_SERVER
tq add "Hello" --why "a test"             # then look at it from another computer
```

**From then on every repository on that computer uses the server.** What lies in the inbox of the
computer stays there and is not moved by itself: with the variables unset, `tq sort` shows it again.
Sort it before you switch. The items of **one** computer can also go to the server as they are, with
their numbers, dates and history, as long as the project has nothing on the server yet:

1. Update tq on both sides to the same version, and note nothing until the last step.
2. Copy `buffer.db` with SQLite's backup, not as a file. It lies in the folder of the project under
   `~/.local/share/tq` (on a Mac `~/Library/Application Support/tq`). With Python, in that folder:

   ```sh
   python3 -c "import sqlite3 as s; s.connect('buffer.db').backup(s.connect('/tmp/inbox.db'))"
   ```

3. Bring the copy to the server, and there, with the name of the project from its `.tq.toml`:

   ```sh
   p=site-300e
   systemctl stop tq
   install -d -m 700 -o tq -g tq /var/lib/tq/$p
   rm -f /var/lib/tq/$p/buffer.db-wal /var/lib/tq/$p/buffer.db-shm
   install -m 600 -o tq -g tq /tmp/inbox.db /var/lib/tq/$p/buffer.db
   systemctl start tq
   ```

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
   - **Setup script:** the content of
     [claude-cloud-setup.sh](https://github.com/ostrenkiy/tq/blob/main/deploy/claude-cloud-setup.sh).
     It installs tq, sets up its reminders and tells the agent about it. There is no key in it.
2. Save it and open it again. Under **Network secrets**, choose **Add secret**, of the type **Bearer**.
   **Allowed websites** is `inbox.example.com`, the header `Authorization`, the prefix `Bearer`, and the
   value is the key of the line `cloud` in `/etc/tq/keys`. The key stays outside the machine, and the host
   can be reached with it. In a Team or Enterprise plan you may see a
   [shorter form](https://code.claude.com/docs/en/cloud-environments#add-network-secrets).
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

## Updates by themselves

Without this, somebody logs in for every new version. With it, the server fetches a published version
itself. Nobody gets access to the server for it. The program for this is in the download for Linux,
**from the first version after v0.3.0 on**, so install that one by hand once, with the block of step 2.
Then, in the folder where the block unpacked it:

```sh
sh "tq-$v-linux-$a/server-update.sh" --install --report-to site-300e
```

It looks for a new version every hour. Each time there is one:

1. It downloads it, and stops if the checksum is not the published one.
2. It stops the server, copies the inbox, and tries the new version on a throwaway copy, with nobody
   connected. If that cannot read and write every project, the old version goes on.
3. It installs the new version and watches for some seconds whether it stays up. If not, the old version
   comes back. What came in meanwhile stays. If the old version cannot read it any more, because the
   format changed, the copy goes back, and what was there is set aside and never deleted.

The server is away for some seconds, and a note made then waits on its computer. After a failure the
server skips that version and takes the next one. `--report-to` names the project whose inbox gets a note
about it, for a person to look at. Without that, only the log knows.

| To | Run on the server, as root |
| --- | --- |
| update now | `systemctl start tq-update` |
| see what it did | `journalctl -u tq-update` |
| try a version again that failed | `tq-update --again` |
| switch it off | `systemctl disable --now tq-update.timer tq-update.path` |

The last three copies are in `/var/lib/tq-update/copies`, and beside them what was set aside. They hold
what the inbox holds. If your server differs from this guide, such as in the name of the service, put
the differences into `/etc/tq/update.conf`; the names are at the top of the program.

**What you trust with this:** a new version installs itself, with the rights of root. So whoever can
publish in `ostrenkiy/homebrew-tap` can change your server, without you looking at it first.

### Let a release say when

If you publish tq yourself, the release can tell the server, and nothing is looked for every hour:

```sh
tq-update --install --push
```

This makes a key of its own in `/etc/tq/update-key`. `POST https://inbox.example.com/update` with
`Authorization: Bearer KEY` then starts an update, and the answer is the version that runs, such as
`{"version":"v0.4.0"}`. The same address with `GET` only answers. A GitHub workflow that asks until the
new version runs is in [tell-server.yml](https://github.com/ostrenkiy/tq/blob/main/release/tell-server.yml).
No other port has to be open. After a restart the server still looks by itself once.

**If that key leaks:** whoever has it can see which version runs, and can make the server look for the
published version now. The key cannot choose a version or an address, does not open the inbox, and is no
way to log in. To replace it, delete the file and run the command again.

## Backup and update

- **Backup:** the daily backup of the machine holds everything. For a copy of your own, stop tq, copy
  `/var/lib/tq` and start it again.
- **Update the server first**, then the computers. An older tq on a computer goes on working with a newer
  server, so there is no hurry. If the server updates itself, wait until it did. An older server refuses what it does not know, and
  says so. By hand, make a copy before: a newer tq can change the format, and an older one cannot open that. Then
  run the block that installs tq again, with the new version, and `systemctl restart tq`.

## Stop using it

Unset the two variables. The computer uses its own inbox again. What is on the server stays there until
you delete it.
