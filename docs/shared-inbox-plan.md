# Shared inbox: build plan

Written on 2026-12-24 against commit `1e9b5fb`, from the
[build brief](https://claude.ai/artifact/EWBDJEBqKhC9vyNmConExv). The owner decided that v1 gets an
inbox on a server that people run themselves (`DECISIONS.md`, "Noted in sessions"). The choices
below are the agent's, unless a line says otherwise.

## Status

Steps 1 and 2 are built (2026-12-24), on top of the fix of
[issue 14](https://github.com/ostrenkiy/tq/issues/14). What was chosen on the way is in
`DECISIONS.md`, under "One item, one entry" and "The inbox on a server". Step 3 is next: before it,
no command uses the inbox of a server. This repository keeps its local inbox until the trial ends,
about 2027-01-05: build and test in scratch repositories, with `TQ_DATA_DIR` in a scratch folder.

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
   ([issue 36](https://github.com/ostrenkiy/tq/issues/36),
   [issue 31](https://github.com/ostrenkiy/tq/issues/31)).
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
  same ticket, since tq hears of it only afterwards, through `--placed`. The contract is enough for
  it. Step 3 adds the command: it reserves the item for the session, for some minutes, and
  `--placed` from that session ends the reservation. Its name and its time are still open.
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

- [ ] **Invisible Hangul letters no longer reach an agent unescaped.** Some of them pass the output
  sanitiser (`internal/cli/sanitize.go`), so a title can carry text that a person does not see and
  an agent reads. In a local inbox the notes are a person's own. In a shared one they come from
  everybody with a key, and the brief puts them into other people's sessions. `PROBLEMS.md` lists
  the conjoining vowels and finals; the fix has to look at the Hangul fillers as well. It is work of
  its own, [issue 47](https://github.com/ostrenkiy/tq/issues/47), not a step of this plan, and has
  to be merged before step 5.

## Known limits, to settle in a later step

- **A session that dies between the send and the record.** The reservation runs out, the item is
  still in the inbox, and a second send makes a second entry. The GitHub home can find its own issue
  after a lost answer; the Markdown home cannot. Step 3 should at least say that an earlier send
  never reported back.
- **An agent has to ask for its reservation.** If it creates a ticket without one, tq cannot stop a
  second session from doing the same. The skill has to say so.
- **A lost answer to `Ask`** is not repeated: the items are marked as asked, and that session is not
  asked about them. The brief still lists them.
- **A note that waits for the network has no number** (step 3): the server gives out B-1, B-2 and so
  on, so `tq add` cannot print one while it is offline.
