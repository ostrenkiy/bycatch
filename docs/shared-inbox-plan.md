# Shared inbox: build plan

Written on 2026-12-24 against commit `1e9b5fb`, from the
[build brief](https://claude.ai/artifact/EWBDJEBqKhC9vyNmConExv). The owner decided that v1 gets an
inbox on a server that people run themselves (`DECISIONS.md`, "Noted in sessions"). The choices
below are the agent's, unless a line says otherwise.

## Status

Steps 1 to 4 are built (2026-12-24), on top of the fix of
[issue 14](https://github.com/ostrenkiy/tq/issues/14). What was chosen on the way is in
`DECISIONS.md`: "One item, one entry", "The inbox on a server" and "The commands on a shared inbox".
Step 5: a first server runs on DigitalOcean since that day, a Windows computer and a cloud thread of
a Claude project shared it, and the [guide](shared-inbox.md) is written from that. Not tried yet:
Codex in the cloud, and sending an item home from a cloud session. Keys for some projects
were added to v1. Since 2026-12-25 this repository
uses the server on the owner's Windows computer and MacBook and in cloud threads
([why and how](decisions/2026-12-25-tqs-own-inbox-moves-to-the-server.md)): build and test in scratch
repositories, with `TQ_DATA_DIR` in a scratch folder and `TQ_SERVER` empty.

## For every home, not for this repository

tq is a layer between tools, and the way this repository is set up is one case of many. So the
server and the contract know no home: a kind may go to an issue tracker through an adapter, to a
file, or to a tool that only the agent can reach, such as Linear through its connector. Every rule
below has to hold for all three. Which homes there are and how `tq init` chooses them is not decided
here (issues 17 and 19).

## The steps

Each step is one pull request. Steps 1 to 3 need no server on the internet.

1. **Widen the buffer contract**: the sender's id and the reservation (below).
2. **Serve it**: the inbox operations in `internal/server` behind the present key check, and a
   client that passes `buffertest.Run` over HTTP with the rules of `internal/client/http.go`.
3. **Switch the command over**: `LoopAt` and `loopOff` in `internal/cli/loop.go`, the hooks, the
   notes that wait for a network, and the text of `tq init`. A server too old for the inbox gives a
   clear error, and nothing falls back to the tracker. An agent that puts an item into a tool itself
   can reserve it first (below).
4. **Make the GitHub adapter work in a cloud session**, where only REST through `gh api` is allowed
   ([issue 36](https://github.com/ostrenkiy/tq/issues/36)).
5. **Write the guide and try it for real.** The owner chooses first where the server runs.

## Step 1: the contract

### A repeated note stays one item

- `Note` gets `Key`, an id made by the sender: 128 random bits as text. `loop.Note` makes one for
  every note.
- `Add` with a key the buffer already has adds nothing and returns the item it has, as it is now.
  That holds for a sorted item too: the note arrived, and somebody has dealt with it. So the key
  stays when sorting takes the text away.
- An empty key is never a repeat. Rows from before the upgrade have none.

### An item is sent by one session at a time

```go
// Reserve keeps the item for one holder, for as long as d by the buffer's own clock.
Reserve(ctx context.Context, id int64, holder string, d time.Duration) (Item, error)

// Release gives a reservation back. Without one of this holder it changes nothing.
Release(ctx context.Context, id int64, holder string) error
```

- **The holder is a random text for each send**, not the session: one session can run two sends at
  the same moment.
- `Change` and `Sorting` get `Holder`. While a reservation runs, `Reserve`, `Update` and `Sort` by
  anybody else change nothing and return a `*ReservedError`, which says until when.
- **A reservation that ran out stops nobody**, its old holder included: a slow send can still
  record where the item went, unless another holder has reserved or sorted the item since.
- `Sort` ends the reservation. `Ask`, `List` and `EndSession` do not look at it.
- `loop.Send` reserves before it changes anything, sends what `Reserve` returned, and releases on
  every way out that did not send.
- **For a send by an adapter it lasts two minutes.** The slowest one today, GitHub, may take 30
  seconds for its questions and 30 for making the issue. The caller gives the time, so a home that
  needs longer can have it.
- **An agent that places an item itself needs one too.** Otherwise two sessions can both create the
  same ticket, since tq hears of it only afterwards, through `--placed`. So `--send` for such a home
  reserves the item for the session, for 15 minutes, and `--placed` ends the reservation.
- The buffer's own clock decides, so over HTTP it is the server's: two machines can disagree about
  the time. The time an item was noted stays the sender's.

### The file

The next version of `buffer.db` adds to `item`, and changes no row:

```sql
ALTER TABLE item ADD COLUMN note_key   TEXT NOT NULL DEFAULT '';
ALTER TABLE item ADD COLUMN held_by    TEXT NOT NULL DEFAULT '';
ALTER TABLE item ADD COLUMN held_until INTEGER;
CREATE UNIQUE INDEX item_note_key ON item(note_key) WHERE note_key <> '';
```

The upgrade itself came with the fix of issue 14: an ordered list of steps in `internal/store`, one
for each version, run in one write transaction. Version 2 is the table of kept copies. **This step
is version 3**, one more entry in that list. Bringing an item back uses its row and its id again, so
`note_key` survives; the test for that belongs to this step. `tq.db` stays at version 1.

An older `tq` cannot open an upgraded file, so the owner is asked before a new build is installed on
a computer with a real inbox.

### Tests

New cases in `buffertest.Run`, which the SQLite file and `Memory` both have to pass:

- [x] The same key twice gives one item, also from eight writers at the same moment.
- [x] A repeat after the sort returns the sorted item and puts nothing back into the buffer.
- [x] Notes without a key are never taken for repeats.
- [x] Of many holders that reserve one item at the same moment, exactly one gets it.
- [x] Nobody but the holder changes or sorts a reserved item, and the error names the time.
- [x] After the time has run out another holder gets the item, and the first can no longer sort it.
- [x] A release by somebody else changes nothing.
- [x] Reserving a sorted item gives a `*SortedError`, and one that is not there `ErrNotFound`.

Beside the contract:

- [x] `internal/buffer`: a version 1 file with open, waiting and sorted items opens after the
      upgrade with all of them, also when several processes open it at once.
- [x] `internal/buffer`: a note repeated after its item was sorted and brought back finds that item.
- [x] `internal/loop`: two sends of one item at the same moment reach the home once; a send that
      failed can be repeated at once.
- [x] The scenario tests pass unchanged.

## Before people share an inbox

- [x] **Invisible Hangul letters no longer reach an agent unescaped**
  ([issue 47](https://github.com/ostrenkiy/tq/issues/47)). They could carry text that a person does
  not see and an agent reads, and in a shared inbox the notes come from everybody with a key.

## Known limits, to settle in a later step

- **A session that dies between the send and the record.** The reservation runs out, the item is
  still in the inbox, and a second send makes a second entry. The GitHub home can find its own issue
  after a lost answer; the Markdown home cannot. Step 3 should at least say that an earlier send
  never reported back.
- **An agent can still go around the reservation**, by making a ticket without `tq sort --send`.
- **A lost answer to `Ask`** is not repeated: the items are marked as asked, and that session is not
  asked about them. The brief still lists them.
- **A note that waits for the network has no number**: the server gives out B-1, B-2 and so on, so
  `tq add` says that the note gets one later.
- **An entry that was lost together with its machine**, such as a cloud session's that was never
  committed, does not come back by itself. Nobody else can tell that it is gone.
