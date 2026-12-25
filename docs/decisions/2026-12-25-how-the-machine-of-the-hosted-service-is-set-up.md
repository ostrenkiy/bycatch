# How the machine of the hosted service is set up

2026-12-25 · Owner: ostrenkiy

Build notes of issue 175. The design is in
[its own file](2026-12-25-one-service-for-everybody-with-a-space-for-each-person.md); these choices were made by the agent that
built it, and the owner has not confirmed them one by one.

- **Shell scripts and no tool for machines.** There is one machine. Ansible or containers would add a thing to learn and to update,
  and the scripts can be read in one go.
- **A copy is one file that stands alone,** with every inbox and the accounts. Tools such as restic save space by storing parts that
  belong together, and need a login that can delete. The free 10 GB of Backblaze hold a month of copies of 3.5 MB each, which may be some
  thousand notes (a guess: the 3,000 of the rehearsal made 0.45 MB, but their text repeated itself). Above that it costs about $0.70 a month
  for each 100 GB.
- **Locked for a key that is not on the machine** (`age`, with a public key). Whoever gets into the machine cannot open older copies. The price:
  if the owner loses the key file, no copy can be opened by anybody.
- **The login on the machine can only add.** Deleting is left to a rule of the storage. A normal backup login would let an intruder
  delete the copies together with the data.
- **One user makes the copies and another sends them.** The first has to read the notes, as the server does, and the second has to know the
  login. So whoever takes over the server gets no login, and a copy that could not be sent waits.
- **A restore takes no copy on trust.** The lock is a public key, so it does not say who made a copy.
- **The machine checks itself through its public address and gives a sign of life to a watcher.** When the sign does not come, the watcher
  reports. That covers a dead machine, a dead network and a mistake in the check. The other way round, an outside check that saves and reads
  a note, would need a program at yet another company. The watcher looks at the two addresses from outside as well.
- **A program sets up the storage,** because the web pages of Backblaze offer no key that can only add. It asks for the master key once, on the
  owner's computer, and tries the limits instead of trusting that they were set. It is in Go like the rest of the repository, and no part of
  what people install.
- **The yes to an update names the checksum.** A version alone would let somebody swap the download after it was looked at.
- **Copies follow file names and not the layout:** every `.db` file below the data folder. So the accounts and spaces can be arranged freely.
- **The machine restarts by itself at 03:40 UTC** when a security update of the system needs it.
