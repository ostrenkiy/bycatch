# How people sign in to a server they share

2026-12-25 · Owner: ostrenkiy

The owner chose sign-in for invited people (issue 132) and one service with separate accounts for everybody. This is
its first part: `internal/account` and `internal/account/web`. No command serves them yet, so nothing
changes for anybody. The agent that built it chose the following.

**Who gets in**

- **An invitation names a GitHub user, once, for 30 days.** The account then holds on to the number behind the name,
  because GitHub names can change hands. Nothing is kept about somebody without an invitation.
- **GitHub is asked for no right at all**, and its token is forgotten with the request. No password exists.
- **An account and its space are two things.** Folders carry the space's id, a random one. A team can share a space
  later without moving data. A way to sign in is a row of its own, so that e-mail can be added to an account.

**Persons and programs**

- **A key never becomes a signed-in browser.** What only a person may do takes the cookie: connect a
  computer, make or take back a key, download, delete. So a yes from a person can be told apart from one that an agent sent with a key.
  The limit: an agent that controls the browser in which the person is signed in looks like that person.
- **A computer is connected as RFC 8252 and RFC 7636 describe it:** the program listens on 127.0.0.1, the person says
  yes in the browser, and a code that lasts two minutes and works once is traded for the key. There is no short code to
  type in, because tricksters use that way to connect themselves to somebody else's account.
- **Of every secret only the SHA-256 fingerprint is stored.** They have 256 random bits, so a slow fingerprint would add
  nothing. A key is looked up at each request, and one that was taken back stops with the next.
- **Taking a computer's key back does not sign its browser out**, so the page offers "Sign out everywhere" beside it.
  A browser stays signed in for seven days.

**Limits and the log**

- Attempts are counted for each address, and an IPv6 connection counts as one. **A key that works is never held up by wrong
  ones from the same address**, because cloud sessions of many people share addresses. The counts are in memory
  and start anew with the server.
- The log says what happened, with the ids of the account and the key and the rough part of the address. It has no names.

**Pages**

- Few, without any script, and nothing is loaded from elsewhere. The key for cloud sessions is shown once, in the answer to the form.
- Deleting stops all keys first, then deletes the notes, then the account. If the notes cannot be deleted, the page says so and
  the person can go on.
- The pages and the programs' address can be two host names. The cookie belongs to the pages' host alone.

Left for the second part: serving it, the folder of each space, limits on notes and storage, `bycatch login`, and the
command that invites. An app that signs in, such as Claude, gets a kind of key of its own (issue 134).
