# A server with keys counts for each address

2026-12-25 · Owner: ostrenkiy

Build notes of issue 211, chosen by the agent that built it.

- **The same counter and numbers as the server with accounts:** 30 wrong keys and 6,000 requests in ten minutes. The counter moved into a
  package of its own, `internal/limit`.
- **Requests are counted for the address and not for the key.** With accounts it is the other way round, because cloud sessions of many people
  share addresses. A server with keys belongs to one person or team, and a stranger has no key to be counted by.
- **A wrong key is counted after the look at it.** So nobody can lock out the owner by trying wrong ones from the same address. Too many
  requests do lock out everybody behind that address, for ten minutes at most.
- **Without an address there is no limit:** programs on the same machine, and a proxy that does not say who calls. One caller would use up what everybody has.
- **An IPv6 connection counts as one** (its first 64 bits), and the log says only the rough part of an address, once in ten minutes.
- **It is no wall against many addresses at once.** That needs the provider of the machine.
