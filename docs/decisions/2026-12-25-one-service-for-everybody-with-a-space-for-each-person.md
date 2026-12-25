# One service for everybody, with a space for each person

2026-12-25 · Owner: ostrenkiy

ostrenkiy decided on 25 December 2026 that the hosted Bycatch is one service. The owner and the friends use the
same server and the same version, each with a sign-in of their own. This replaces the plan of two servers, one for
the owner and one for friends. Running a server of one's own stays possible, with the same program.

The rest was drawn up by Claude. ostrenkiy saw it the same day as a page in simple words, with its cost and its risks,
and chose to have it built as drawn:

## Parts

- **The product is an API, and the chat is its interface.** Claude Code, Codex, the Claude app and ChatGPT talk to
  one API. Our own pages do only what a chat must not: sign in, say yes to a new computer or app, show and take back
  keys, export, delete. They are no place to manage notes.
- **One program with two addresses.** `api.bycatch.ai` is for programs: `/v1` for the command, `/mcp` for apps.
  `app.bycatch.ai` is for people. A browser's cookie counts only at the second and a key only at the first, so a
  website cannot use the API through somebody's browser. The program listens on two local ports, and the proxy
  leads each name to one of them, so no forwarded host name has to be trusted. `bycatch.ai` stays the website, on
  another machine.
- **These addresses are meant for good.** An app keeps the address of its connector, and in Claude it cannot be
  changed, only removed and added again. They have to be right before the first friend connects.
- **No separate services yet.** Sign-in, pages, API and connector are packages of one program. Splitting them now
  would add parts that can fail and protect little.
- **The server holds no key to anybody's tools or code.** A yes given in an app is saved, and the note goes home
  when an agent next works where it can reach that home.

## Whose data is whose

- **A space is not an account.** Each account gets one space with a random id, and a folder with that id holds its
  inboxes. A key opens one space. A team can later be a space with several accounts, without moving data.
- **Accounts, keys and sign-ins lie in a small database of their own.** Keys are kept as fingerprints and end at once
  when they are taken back. A sign-in is known by GitHub's number for the person, since a name can change hands, and
  an account can have more than one way to sign in.
- **One way to sign in for all:** the authorization code flow with PKCE. `bycatch login` uses it, and so will the
  apps, which also need tokens that end soon, are renewed, and open only `/mcp`.
- **A yes says how it came:** from a page, through an app, or from a program.
- **The hosted server offers the inbox and not the old tracker,** and closes inboxes that nobody uses.
- **Whoever runs the server can read the notes.** People are told so before they sign in. The log says who did what
  and when, never a title or a text.

## Keeping it running

- **Copies every 15 minutes to another company,** encrypted, kept for 30 days, beside the daily backup of the
  machine. A daily copy alone could lose a day. They are made with `VACUUM INTO`. Taking a key back or deleting an account makes a copy at once, so that a
  restore does not undo it. A restore on an empty machine is tried before the first friend, and then every
  three months.
- **Publishing a version does not install it here.** A second step does, with a key that GitHub does not hold.
  Otherwise whoever can publish could reach everybody's agents. The new version first opens a copy of every inbox
  and of the accounts, with nobody connected, and goes back if something fails. Everybody gets it at the same time.
- **It is watched from outside.** Another service checks every few minutes that a test account can save and read a
  note, that the last copy is fresh, and that the disk and the certificate are fine. The status page lies elsewhere.
- **When it is down, work goes on.** A note waits on the computer and is sent once the server answers. In a cloud
  session it is lost if the machine goes first. Nobody is on call at night, and people are told so.
- **A bigger machine comes before several.** The first step is the same machine with more memory. The next is a new
  one, filled from the copies, with the address moved over. Spaces share nothing, so they can later be spread over
  several machines behind the same address.

## Moving between servers

One operation carries whole notes with their lasting id, owner, answers and former number, and can be repeated
without doubling them. It serves all cases: from a computer into the service, from a server of one's own into it, and
back. The export is a folder of the same SQLite files, which `bycatch serve --data` opens. The source stays as it was
until the person deletes it.

## Before the first friend

1. An attack on the finished service: another person's notes, keys, sign-in, and what an app may do.
2. A restore on an empty machine, with the time it took.
3. The owner's own notes on the service for some days.
4. A page in plain words: who runs it, what is stored, that the operator can read it, how to leave.

## What was tried

On 25 December 2026, on a cloud machine with 4 cores, with today's server and one key: 8 writers saved 28,072 notes
in 300 inboxes in 8 seconds, median 1.9 ms, with 121 MB of memory. A copy of all 300 made meanwhile took 0.6 seconds,
all 300 were whole, and a second server answered from them. Opening, listing and closing an inbox of 40 notes took
0.6 ms, so closing unused ones costs little. A small rented machine is slower. Sign-in, the apps, copies to another
company and a move to another machine were not tried.
