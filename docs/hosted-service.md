# The hosted service: its machine

For whoever runs the one service that everybody shares
([why it is built like this](decisions/2026-12-25-one-service-for-everybody-with-a-space-for-each-person.md)). For a
server of your own you need none of this: [One inbox for several computers](shared-inbox.md).

**State on 26 December 2026:** the machine is rented and runs v0.7.0, for its owner only. Copies arrive at the storage, one of them was
restored on an empty machine, and the watcher raised an alarm when it had to. How the service itself works, from inviting somebody to its limits: [service.md](service.md).

## What runs where

| Where | What |
| --- | --- |
| The machine | Caddy with two names. The one for programs leads to `127.0.0.1:7878`, the one for people to `127.0.0.1:7879` |
| A storage at another company | A locked copy every 15 minutes, kept for 30 days |
| A watcher at a third company | Waits for a word from the machine every 5 minutes, looks at both addresses itself, and has the status page |
| The owner's computer or password manager, and nowhere else | The key that opens the copies, a login that reads the storage, the key that approves updates |

On the machine: settings and secrets in `/etc/bycatch`, data in `/var/lib/bycatch`, the last three copies from before an
update in `/var/lib/bycatch-update/copies`. The server and the part that makes the copies cannot read the login of the storage. The part
that sends them runs as another user, `bycatch-send`, and cannot read a note.

## Set it up

1. Rent a machine with Ubuntu 24.04 and daily backups. Point both names to it (records of type `A`, and `AAAA` if it has
   such an address).
2. **The storage and the key for the copies.** Make an account at Backblaze, and on your own computer run

   ```sh
   go run ./deploy/hosted/storage
   ```

   It asks for the master key of the account and does not show it. It makes a private bucket that hides copies after 30 days and deletes
   them after 30 more, a key that can only add, one that can only list and read, and the key of `age` that opens the copies. Then it tries with
   the two keys whether the storage refuses what it has to refuse. Everything lands in `~/.config/bycatch-service`, for this user only, and
   nothing secret on the screen. Afterwards make a new master key at Backblaze, which ends the one you pasted.

   **Put `bycatch-copies.key` into the password manager at once.** Without it nobody can open a copy.
3. **Another storage** works as well if it speaks S3, keeps old versions of a file, deletes by a rule, and has logins that can add and
   neither read, list nor delete. Set that up by hand, and make the key with `age-keygen`.
4. **The watcher**, with Better Stack as the example: a heartbeat every 5 minutes with 10 minutes of grace, a monitor for
   `/healthz` at each of the two addresses, and a status page.
5. Copy `deploy` to the machine, make `service.conf` from `deploy/hosted/service.conf.example` with the lines of
   `service.conf-part`, and run

   ```sh
   sh deploy/hosted/setup.sh service.conf
   ```

   It can be run again at any time, for a changed setting or a new version of these scripts. It never replaces the
   program: updates do that.
6. Put the secrets into their files in `/etc/bycatch`, one line each, and never into a conversation. For all but `copy-login` run

   ```sh
   ssh -t root@MACHINE bycatch-secrets
   ```

   It asks for one after the other, shows none, and starts the service. It can be run again; Enter alone leaves a secret as it is.
   `copy-login` is a file already: `scp` it to `/etc/bycatch/`.

   | File | What |
   | --- | --- |
   | `service.toml` | `github_id` and `github_secret` of the sign-in ([service.md](service.md)). The addresses are there already. Until both are in, the service does not start |
   | `copy-login` | the file of this name that step 2 made: `KEYID:KEY` of the key that can only add |
   | `watch-key` | nothing to do: `setup.sh` makes it, for an account that no person has and nobody can sign in to. On a machine from before that, take the old key back on the account page and run `sh deploy/hosted/watch-key.sh` |
   | `heartbeat` | the address of the heartbeat |

7. Look: `systemctl start bycatch-copy bycatch-watch`, then
   `journalctl -u bycatch-copy -u bycatch-send -u bycatch-watch`. Then stop the
   service for ten minutes and see that the watcher writes to you.

## Install a new version

Publishing does not change this machine. Somebody says yes to one version and the checksum of its download, which is in
`checksums.txt` of the release:

```sh
ssh -i APPROVAL-KEY root@MACHINE v1.2.3 SHA256
```

That key can do nothing else, and GitHub does not have it. In `/root/.ssh/authorized_keys`:

```
restrict,command="/usr/local/sbin/bycatch-approve" ssh-ed25519 AAAA...
```

Without a version it says which one is published and waits. The new version is then tried on a copy, installed, watched, and taken
back if it fails, as on a server of your own. If the published download is another one than you approved, nothing happens.

The trial opens, reads and writes the accounts and every space on the copy (`bycatch serve --try`). If the new version fails later,
accounts and spaces go back together to the copy from before the update, unless the old version can still read everything. What was
there is set aside beside the copy. A key that was taken back in those seconds and an account that was deleted stay so, and everybody
signs in again in the browser. If that cannot be read any more, every key is taken back, no account is touched, and the log says "Look at
once". A power cut in the middle is made good by the next run, two minutes after the machine is back.

## When the machine is gone

Practise this before the first friend, and then every three months. Write down how long it took.

1. Rent a new machine and run steps 5 and 6 there, `service.toml` included. Set `version` and `checksum` to the version that ran last. Leave
   `copy-login` empty until the restore is done.
2. Download the newest copy from the storage, in the web pages of Backblaze or with the login in `storage-read`. If somebody else was on the old machine, take one from before that: with the
   login there one can add false copies, though not change the true ones.
3. Bring it and `bycatch-copies.key` to the machine:

   ```sh
   sh deploy/hosted/restore.sh COPY.age bycatch-copies.key && rm bycatch-copies.key
   ```

   It takes no copy on trust, because the lock says only who can open one and not who made it. It checks everything first and changes nothing if the copy is damaged, the key is wrong or the program is too old. What was there
   is set aside.
4. Point both names to the new machine. They keep their addresses, and every key goes on working, so nothing changes for anybody.

What was written after the last copy is lost: 15 minutes at most. A key that was taken back and an account that was deleted
stay so, because the server asks for a copy at once.

## What was rehearsed

On 25 December 2026, on three throwaway Ubuntu 24.04 machines on one computer, with 3,000 notes in 300 inboxes. The storage was a
[Versity S3 Gateway](https://github.com/versity/versitygw), and the watcher a small program.

- **From an empty machine to a running service:** 38 seconds.
- **A copy** of all 300 inboxes took 4 seconds and 0.45 MB; real notes take more, because these repeated one text. Unchanged data is not sent again, except once a day.
- **The machine's own login** was refused when it tried to read, list or delete a copy or to switch off versions. Overwriting a copy
  left the old version there.
- **The watcher** reported a stopped service, stopped pages, a stopped proxy, a copy that was too old, an inbox that could not be opened and
  a certificate that ends soon.
- **The storage was away** while three copies were made. They waited and went out when it was back.
- **Forged copies**, with a link in them, a path that leads out or a file too many, were refused by the restore.
- **An update:** a published version alone changed nothing. A yes with another checksum was refused, and so was everything that is no
  version. With the right one it went from v0.5.0 to a made-up later version in 20 seconds.
- **A restore** on another empty machine: 38 seconds with the setup, and every inbox had the same content as before.

**With accounts,** on two more machines: 20 people with 400 notes in 40 inboxes. After an approved update and after a restore on an empty
machine every inbox held exactly the notes of its person, and the keys from before still worked. A test in `release` lets a version with
another format fail after the switch: accounts and spaces went back together.

**With v0.6.0 as it was published,** on 26 December, on two more: from a machine with the packages to a waiting service in 6
seconds, and a restore on the second in 12 with the setup. `bycatch login`, `move` and `logout` worked over https through Caddy.

## What was attacked

On 26 December 2026, before any machine was reachable, with two made-up accounts over https and by reading the code:

- **The notes of somebody else:** their key, their app, their ids and paths that lead out of a space opened nothing.
- **The wrong door:** a cookie at the address for programs, a key at the pages, the token of an app where a key belongs.
- **The browser:** every form sent from another site, false states and codes, redirects to another address.
- **Lies about who calls:** a false `Host` or `X-Forwarded-For` changed neither the limits nor the log.
- **Floods from one address:** 2,000 wrong keys, 400 slow connections, bodies of 5 MB. A right key worked meanwhile, and the
  program stayed at 23 MB. A flood from many addresses has to end at the provider of the machine.
- **From inside the machine:** the server's user cannot read the login of the storage, the key of the watcher or what waits to
  be sent, and the sender cannot read a note.

Two things were changed. Caddy's address for changing settings is off, because every program on the machine could use it. And a
note that waits for a yes is shown to an app in full, since a yes is to the whole text; v0.6.0 still cuts a reason after 700
characters.

**On the rented machine,** the same day: `/healthz` at both addresses with real certificates, the sign-in with GitHub, a computer that
connected, noted, listed and disconnected, and Claude, which showed the net through `/mcp`. From outside only the ports 22, 80 and 443 are
open, and what a stranger can ask was refused. The newest copy from Backblaze ran on an empty machine after 8 seconds, with the account, the
note and a key that still worked. Better Stack wrote while the watcher had no key.

**Not tried:** a full disk, ARM, a restart of the machine for security updates, an approved update on the rented machine, and ChatGPT.
