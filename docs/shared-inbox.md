# One inbox for several computers and cloud sessions

Without this, every computer has an inbox of its own, and what a cloud session notes is gone with its
machine. With a server, all of them use one inbox: a note made anywhere is in the next brief
everywhere. If you work on one computer, you do not need it.

**It is for one person.** All your computers and cloud sessions share the inbox, and nobody else does. Why, and what to do
with several people, is [below](#one-inbox-for-one-person).

**What was tried** on 2026-12-24: a server on DigitalOcean, a Windows computer, and a thread of a Claude
project in the cloud. A MacBook joined on 2026-12-25. On the same day a fresh agent that had only an earlier version of this guide set up a server and a
computer with Linux on a test machine; where it got stuck, the guide was changed. Not tried yet: Codex,
neither on a computer nor in its cloud.

The quickest way is to let your agent do it. Tell Claude Code or Codex:

> Set up one Bycatch inbox for my computers and Claude's cloud sessions. The guide is at
> https://github.com/ostrenkiy/bycatch/blob/main/docs/shared-inbox.md

## Who does what

**You** do what costs money or needs your sign-in:

1. Rent a small machine with Ubuntu, and let your agent in over SSH.
2. Point a domain name to it.
3. Restart Claude Code or Codex on each computer.
4. For cloud sessions: make the cloud environment, put the key into it and choose it. This needs a paid
   Claude plan.

**Your agent** can do the rest: the server, the keys, the settings of a computer, updates and backups.

**Agents:** ask first where the machine is and how you get in, which name it has, and which computers
take part. If more than one person is to use it, show them [One inbox for one person](#one-inbox-for-one-person) first. Get a yes before anything that costs money. Never print a key into the
conversation: write it from file to file, and tell the person which file to copy it from. Run each block
once; the one that makes the keys refuses to replace them.

Bycatch has to be v0.5.0 or newer on the server and on every computer. If it is not on your computer yet,
start with [Getting started](https://github.com/ostrenkiy/homebrew-tap/blob/main/GETTING-STARTED.md): it
installs Bycatch and sets a repository up with `bycatch init`. Commit and push the files that `bycatch init`
makes, or a cloud session does not see them.

## Before you start: who can read what

**A key opens every project of the server, or only those you name.** Whoever has it can read and change
everything there. Each computer and each cloud environment gets a key of
its own. Then you can take one back, and `bycatch sort B-7` says whose key a note came with.

### One inbox for one person

**Don't give a colleague a key to your inbox.** Agents note things without asking, also what you said in passing. Whoever has a key
gets the titles at the start of their next chat, before you have looked at them, and can read the reasons, change a note or
drop it. A doubt about somebody's work can reach that person this way. Their agent may also follow a wish that was yours.

- **Several people, one server:** use [the server where each person signs in](service.md). Everybody has a space of their own there.
- **What colleagues should know** goes where your team looks already, such as the tracker or the wiki. Send a note there once you
  have read it.

### What goes to the server

**What a note takes along.** Its title and reason, who noted it, the branch and the commit, and the names of the files it is about.
The words of your chat stay on your computer, unless the agent puts some into the title or the reason itself. `origin = "off"` under `[buffer]` in
`.bycatch.rules.toml` leaves out the branch, the commit and the files too.

If you want a few lines from around it as well, write `lines_on_server = true` there, beside `origin = "lines"`: what you asked, what the
agent said last, and five lines of code. Whoever has a key for the project can read them. What looks like a password or a key is left out,
which cannot catch everything. Update Bycatch on every computer first: up to v0.7.0 it refuses a file with this line, and
it sends the lines along without it.

**A repository gets in once you say so, on each computer.** Which project it belongs to is in a file that
everybody can read, so Bycatch asks before it uses the inbox of that name. How is said below, for a
[computer](#say-yes-to-your-repositories) and for the [cloud](#4-connect-claudes-cloud-sessions).

The server holds the items and nothing else. It sends nothing to GitHub or any other tool, and needs
no access to your code. What a session reads from it was written by others: Bycatch marks it as text, and
an agent can still be misled by what it reads.

**One address cannot keep it busy.** After 6,000 requests or 30 wrong keys in ten minutes the server refuses more from that address for the
rest of the ten minutes. A right key goes on working when somebody else tries wrong ones from the same address. This needs a proxy that says who
calls in `X-Forwarded-For`, as Caddy does. A flood from many addresses has to be stopped at the provider of the machine.

**Open the code of strangers without the key.** That is a repository you don't know, or the branch of a pull
request from somebody you don't know. Its files can talk to your agent, and an agent that has the key can read
your notes and write into them. So use another cloud environment for it, one without `BYCATCH_SERVER` and without
the key, or a user of its own on a computer. Where you can, give that session no right to push either.

## 1. A machine and a name

A small virtual machine is enough: Bycatch and the proxy use less than 200 MB of memory. On DigitalOcean
the smallest one cost $4.00 a month in December 2026, and daily backups $1.20. A container service
without a lasting disk does not fit, because the inbox is a file.

- Take Ubuntu, and switch on daily backups.
- Let in ports 80 and 443 for everybody, and 22 (SSH) only for yourself.
- At whoever runs your domain, add a record of type `A`, such as `inbox.example.com`, with the address
  of the machine.
- **No domain?** Buy one, or take a free name from a service for dynamic DNS. The server needs a name,
  because Bycatch sends a key only over https. Which free service works well has not been tried.

## 2. Run the server

On the machine, as root. Install Caddy, which gets the certificate for https and renews it:

```sh
apt update && apt install -y caddy
```

Install Bycatch. The same block updates it later; it stops when the download is not the published one:

```sh
v=v0.8.0                                      # the newest is at the address below
a=$(dpkg --print-architecture)                # amd64 or arm64
at=https://github.com/ostrenkiy/homebrew-tap/releases/download/$v
cd "$(mktemp -d)" &&
  curl -fsSLO "$at/bycatch-$v-linux-$a.tar.gz" && curl -fsSLO "$at/checksums.txt" &&
  sha256sum -c --ignore-missing checksums.txt && tar -xzf "bycatch-$v-linux-$a.tar.gz" &&
  install -m 755 "bycatch-$v-linux-$a/bycatch" /usr/local/bin/bycatch.new &&
  mv /usr/local/bin/bycatch.new /usr/local/bin/bycatch && bycatch version
```

Then make a user, a folder and the keys. Take a name for each of your computers, and one for the
cloud:

```sh
useradd --system --shell /usr/sbin/nologin bycatch
install -d -m 750 -o root -g bycatch /etc/bycatch
[ -e /etc/bycatch/keys ] || for name in laptop cloud; do
  echo "$name: $(openssl rand -hex 32)"
done > /etc/bycatch/keys
chown root:bycatch /etc/bycatch/keys && chmod 640 /etc/bycatch/keys
```

For another key later, add a line to the file and run `systemctl restart bycatch`.

To let a key open some projects only, write them behind it, with blanks: `bob: KEY site-300e shop-1f2c`.
The name of a project is the one in its `.bycatch.toml`, which is not always the name of the folder.

`/etc/systemd/system/bycatch.service`:

```ini
[Unit]
Description=bycatch shared inbox
After=network.target

[Service]
User=bycatch
Group=bycatch
ExecStart=/usr/local/bin/bycatch serve --inbox --token-file /etc/bycatch/keys --data /var/lib/bycatch
Restart=always
StateDirectory=bycatch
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
systemctl daemon-reload && systemctl enable --now bycatch && systemctl restart caddy
curl https://inbox.example.com/healthz        # ok
```

## 3. Connect a computer

Get the key of this computer from the server into a file that only you can read, not onto the screen:

```sh
(umask 077; ssh root@inbox.example.com "sed -n 's/^laptop: *//p' /etc/bycatch/keys" > ~/.bycatch-key)
```

Bycatch reads two variables, `BYCATCH_SERVER` and `BYCATCH_TOKEN`. Set them for your user, never in a file of a
repository.

**Windows:** user variables reach the apps and the terminal.

```powershell
[Environment]::SetEnvironmentVariable("BYCATCH_SERVER", "https://inbox.example.com", "User")
[Environment]::SetEnvironmentVariable("BYCATCH_TOKEN", (Get-Content "$HOME\.bycatch-key").Trim(), "User")
```

**Mac and Linux:** in two places. The first is for Claude Code, whichever way it is started: add both to
the `env` part of `~/.claude/settings.json`, and keep what else is in the file.

```json
{ "env": { "BYCATCH_SERVER": "https://inbox.example.com", "BYCATCH_TOKEN": "KEY" } }
```

The second is for your terminal and for Codex. Put these lines at the **top** of `~/.zshrc` or
`~/.bashrc`: on Ubuntu, what stands at the end of `~/.bashrc` does not reach every program.

```sh
export BYCATCH_SERVER=https://inbox.example.com
export BYCATCH_TOKEN="$(cat ~/.bycatch-key)"
```

Quit Claude Code or Codex completely, so that they see the variables: closing the window is not enough,
the app goes on in the tray or the menu bar.

**Without the variables Bycatch says nothing and uses the inbox of the computer.** So look whether they
arrived. Let the agent run this in a new session, in a repository with `.bycatch.rules.toml`:

```sh
echo "$BYCATCH_SERVER"                         # in PowerShell: echo $env:BYCATCH_SERVER
bycatch add "Hello" --why "a test"             # then look at it from another computer
```

### Say yes to your repositories

Run this once in each repository that is to use the inbox, on each computer:

```sh
bycatch setup --here
```

For all of them at once, `bycatch setup --projects` lists the repositories on this computer that wait, and you answer
"yes", or "yes to all but 3". An agent shows you the same list and runs `bycatch setup --let-in PATH` for those you said yes to. The
list has the folders that you trusted in Claude Code or Codex, and those Bycatch has seen. It is read on your computer
and sent nowhere. A repository that you took out is not on it.

Your agent can run it after you said yes; it is not set up to do it unasked. Worktrees come along, and another
clone is asked about again. `bycatch init` in a repository says yes to it too. Until then the session starts with one line
that says what to do and has your agent ask you, and `bycatch add` keeps its notes on the computer: they go in with your yes.
`bycatch setup --here --remove` takes it back, and the repository stays out until you say yes again.

After an update from v0.5.1 or older each repository is asked about once more, because those versions did not
write down whether a person had said yes. Nothing is lost in between.

**From then on the repository uses the server.** What lies in the inbox of the
computer stays there and is not moved by itself: with the variables unset, `bycatch sort` shows it again.
Sort it before you switch. The items of **one** computer can also go to the server as they are, with
their numbers, dates and history, as long as the project has nothing on the server yet:

1. Update Bycatch on both sides to the same version, and note nothing until the last step.
2. Copy `buffer.db` with SQLite's backup, not as a file. It lies in the folder of the project under
   `~/.local/share/bycatch` (on a Mac `~/Library/Application Support/bycatch`). With Python, in that folder:

   ```sh
   python3 -c "import sqlite3 as s; s.connect('buffer.db').backup(s.connect('/tmp/inbox.db'))"
   ```

3. Bring the copy to the server, and there, with the name of the project from its `.bycatch.toml`:

   ```sh
   p=site-300e
   systemctl stop bycatch
   install -d -m 700 -o bycatch -g bycatch /var/lib/bycatch/$p
   rm -f /var/lib/bycatch/$p/buffer.db-wal /var/lib/bycatch/$p/buffer.db-shm
   install -m 600 -o bycatch -g bycatch /tmp/inbox.db /var/lib/bycatch/$p/buffer.db
   systemctl start bycatch
   ```

A second computer cannot do that, because both have a B-1.

**Trying a build of Bycatch, or a script that runs it?** Set `BYCATCH_SERVER` empty for it, besides a scratch
`BYCATCH_DATA_DIR`. Otherwise it writes to the real inbox.

## 4. Connect Claude's cloud sessions

Make a [cloud environment](https://code.claude.com/docs/en/cloud-environments) of its own for this, and
use it only for sessions with repositories of your own. Your other cloud sessions stay as they are.

A cloud machine is new for each session, so nobody can say yes on it. The setup script says it for you: it
names your repositories by the address they are cloned from, each with its project, and any other repository
gets nothing. The project belongs to it, because somebody who proposes a change to your repository can write the
name of another project there. Two
things it cannot prevent: a folder that was copied and not cloned can claim an address, and code that runs in a
session can use the key without Bycatch. So give the cloud a key that opens only the projects you need there,
`cloud: KEY site-300e` in `/etc/bycatch/keys` (step 2), and open the code of strangers without the key.

1. At [claude.ai/code](https://claude.ai/code), start a new session, open the environment selector under
   the message box and choose **New environment**:
   - **Network access:** **Limited**, with **Allow package managers**, so that Bycatch can be downloaded.
   - **Environment variables:** `BYCATCH_SERVER=https://inbox.example.com`. Do not add `BYCATCH_TOKEN`:
     everybody who uses the environment could read it.
   - **Setup script:** the content of
     [claude-cloud-setup.sh](https://github.com/ostrenkiy/bycatch/blob/main/deploy/claude-cloud-setup.sh).
     It installs Bycatch, sets up its reminders and tells the agent about it. There is no key in it. **Write
     your repositories into the line `trust=` at its top**, such as
     `github.com/you/site=site-300e`, with the project from its `.bycatch.toml`. In v0.5.1 leave out `=site-300e`.
2. Save it and open it again. Under **Network secrets**, choose **Add secret**, of the type **Bearer**.
   **Allowed websites** is `inbox.example.com`, the header `Authorization`, the prefix `Bearer`, and the
   value is the key of the line `cloud` in `/etc/bycatch/keys`. The key stays outside the machine, and the host
   can be reached with it. In a Team or Enterprise plan you may see a
   [shorter form](https://code.claude.com/docs/en/cloud-environments#add-network-secrets).
3. Choose the environment for a session, or for a Claude project in its settings under **Environment**. It
   counts for new sessions and threads.

A new session then opens with what lies in the inbox, and at the end of a turn the agent is asked once
about what it noted. A question can be answered on any computer: the session that asked hears the answer at
the end of its next turn. This works in the threads of a project too, although they
[do not run the hooks of a repository](https://code.claude.com/docs/en/claude-projects).

To use a newer Bycatch, change the version and the checksum at the top of the script. To undo all this, choose
another environment and take the key back.

**Sending items home from there.** An entry in a file is safe once the session has committed and pushed
it. For everything else the agent uses what the session has: its access to GitHub for the repositories of the session,
and a connector for another tool.

**Codex cloud and CI** need the same line in the script that prepares the machine:
`bycatch setup --trust github.com/you/site=site-300e`. That has not been tried there yet.

**Not on your own computer.** `--trust` goes by the address that a repository says it has, and a folder that somebody
sends you can say any address. On a cloud machine only the repositories you chose are there. On your own computer say
yes to them with `bycatch setup --projects`.

## When the server is away

`bycatch add` keeps the note on that machine and says so. The next Bycatch command that gets through sends
it. In a cloud session the note is lost if the machine goes before that. The other commands say that the
server cannot be reached.

## Take a key back

Delete its line in `/etc/bycatch/keys` and run `systemctl restart bycatch`. The others go on working.

## Updates by themselves

Without this, somebody logs in for every new version. With it, the server fetches a published version
itself. Nobody gets access to the server for it. The program for this is in the download for Linux.
In the folder where the block of step 2 unpacked it:

```sh
sh "bycatch-$v-linux-$a/server-update.sh" --install --report-to site-300e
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
| update now | `systemctl start bycatch-update` |
| see what it did | `journalctl -u bycatch-update` |
| try a version again that failed | `bycatch-update --again` |
| install nothing before you say so | `bycatch-update --install --approve`. It then names the version that waits and the command for your yes |
| switch it off | `systemctl disable --now bycatch-update.timer bycatch-update.path` |

The last three copies are in `/var/lib/bycatch-update/copies`, and beside them what was set aside. They hold
what the inbox holds. If your server differs from this guide, such as in the name of the service, put
the differences into `/etc/bycatch/update.conf`; the names are at the top of the program.

**What you trust with this:** a new version installs itself, with the rights of root. So whoever can
publish in `ostrenkiy/homebrew-tap` can change your server, without you looking at it first.

### Let a release say when

If you publish Bycatch yourself, the release can tell the server, and nothing is looked for every hour:

```sh
bycatch-update --install --push
```

This makes a key of its own in `/etc/bycatch/update-key`. `POST https://inbox.example.com/update` with
`Authorization: Bearer KEY` then starts an update, and the answer is the version that runs, such as
`{"version":"v0.5.0"}`. The same address with `GET` only answers. A GitHub workflow that asks until the new
version runs is in
[tell-server.yml](https://github.com/ostrenkiy/bycatch/blob/main/release/tell-server.yml). No other port has
to be open. After a restart the server still looks by itself once.

**If that key leaks:** whoever has it can see which version runs, and can make the server look for the
published version now. The key cannot choose a version or an address, does not open the inbox, and is no
way to log in. To replace it, delete the file and run the command again.

## Backup and update

- **Backup:** the daily backup of the machine holds everything. For a copy of your own, stop Bycatch, copy
  `/var/lib/bycatch` and start it again.
- **Update the server first**, then the computers. An older Bycatch on a computer goes on working with a
  newer server, so there is no hurry. If the server updates itself, wait until it did. An older server
  refuses what it does not know, and says so. A newer Bycatch can change the format, and an older one cannot
  open that. It copies each inbox to `copies` beside it first. A copy of everything, as above, is still wise. Then run the block that installs Bycatch again, with the new
  version, and `systemctl restart bycatch`.

## A server that still runs tq

Bycatch was called `tq` up to v0.4.0. Such a server goes on working with computers that have Bycatch, but it
gets no new version by itself any more, because those have the new name. Move it once, as root. The keys and
the address stay, so nothing changes on the computers. First run the block of step 2 that installs Bycatch,
and stay in the folder where it unpacked it. Then:

```sh
systemctl disable --now tq-update.timer tq-update.path 2>/dev/null
systemctl disable --now tq; pkill -u tq; sleep 1   # an update started by hand may have left one
cp -a /var/lib/tq /root/inbox-before-bycatch &&
  usermod --login bycatch tq && groupmod --new-name bycatch tq &&
  mv /var/lib/tq /var/lib/bycatch && mv /etc/tq /etc/bycatch &&
  sed 's/\btq\b/bycatch/g' /etc/systemd/system/tq.service > /etc/systemd/system/bycatch.service &&
  systemctl daemon-reload && systemctl enable --now bycatch
sleep 2; curl http://127.0.0.1:7878/healthz   # ok
```

If a line fails, the ones after it do not run, and the server stays switched off. Nothing is lost. As long as
`/var/lib/tq` is there, `systemctl enable --now tq` brings the old server back; if the user is renamed
already, run `usermod --login tq bycatch; groupmod --new-name tq bycatch` before it. Then look at what the
failed line said, delete `/root/inbox-before-bycatch`, and start the block again.

If the server updated itself, switch that on again, with `--push` if a release tells it. It keeps its key and
the project for its reports:

```sh
sh "bycatch-$v-linux-$a/server-update.sh" --install
```

When a session shows its notes again, take out what is left of tq:

```sh
rm -rf /etc/systemd/system/tq.service /etc/systemd/system/tq.service.d /etc/systemd/system/tq-update.*
rm -rf /usr/local/bin/tq /usr/local/sbin/tq-update /var/lib/tq-update && systemctl daemon-reload
```

The copy in `/root/inbox-before-bycatch` holds what the inbox held. Delete it when you no longer need it.

## Stop using it

Unset the two variables. The computer uses its own inbox again. What is on the server stays there until
you delete it.
