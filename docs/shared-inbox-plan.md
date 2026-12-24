# Shared inbox: build plan

Written on 2026-12-24 against commit `1e9b5fb`, from the
[build brief](https://claude.ai/artifact/EWBDJEBqKhC9vyNmConExv). The owner decided that v1 gets an
inbox on a server that people run themselves (`DECISIONS.md`, "Noted in sessions"). The choices
below are the agent's, unless a line says otherwise.

## Status

Nothing is built. Step 1 is designed here and waits for the fix of
[issue 14](https://github.com/ostrenkiy/tq/issues/14), which changes the same contract and the same
file. This repository keeps its local inbox until the trial ends, about 2027-01-05: build and test
in scratch repositories, with `TQ_DATA_DIR` in a scratch folder.

## The steps

Each step is one pull request. Steps 1 to 3 need no server on the internet.

1. **Widen the buffer contract**: the sender's id and the reservation (below).
2. **Serve it**: the inbox operations in `internal/server` behind the present key check, and a
   client that passes `buffertest.Run` over HTTP with the rules of `internal/client/http.go`.
3. **Switch the command over**: `LoopAt` and `loopOff` in `internal/cli/loop.go`, the hooks, the
   notes that wait for a network, and the text of `tq init`. A server too old for the inbox gives a
   clear error, and nothing falls back to the tracker.
4. **Send to GitHub from a cloud session**, where only REST through `gh api` is allowed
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
// Reserve keeps the item for one holder until the given time.
Reserve(ctx context.Context, id int64, holder string, at, until time.Time) (Item, error)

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
- **It lasts two minutes.** The GitHub home may take 30 seconds for its questions and 30 for making
  the issue, so one minute is the longest send today.
- Over HTTP the server's clock decides, because two machines can disagree about the time. The time
  an item was noted stays the sender's.

### The file

The next version of `buffer.db` adds to `item`, and changes no row:

```sql
ALTER TABLE item ADD COLUMN note_key   TEXT NOT NULL DEFAULT '';
ALTER TABLE item ADD COLUMN held_by    TEXT NOT NULL DEFAULT '';
ALTER TABLE item ADD COLUMN held_until INTEGER;
CREATE UNIQUE INDEX item_note_key ON item(note_key) WHERE note_key <> '';
```

An upgrade does not exist yet: `internal/store` refuses a file of any other version. Agreed with the
work on issue 14 on 2026-12-24, as a plan and not yet as code:

- That fix builds the upgrade: an ordered list of steps, one for each version, run in the one write
  transaction in which `migrate` reads the version again, so that two processes opening an old file
  upgrade it once.
- Its own step is version 2, a new table for kept copies. **This step is version 3**, also when both
  are merged before a build is installed: a development build may have made a version 2 file by
  then, which would never get these columns.
- Bringing an item back uses its row and its id again, so `note_key` survives. The test for that
  belongs to this step.
- The kept copies sit behind the `Buffer` contract, so that a server can provide them too.
- `tq.db` stays at version 1, and a file from a newer version is still refused.

This depends on the owner's choice in issue 14. If tq is to keep no copy, that fix leaves `buffer.db`
alone, and this step builds the upgrade itself and is version 2.

An older `tq` cannot open an upgraded file, so the owner is asked before a new build is installed on
a computer with a real inbox.

### Tests

New cases in `buffertest.Run`, which the SQLite file and `Memory` both have to pass:

- [ ] The same key twice gives one item, also from eight writers at the same moment.
- [ ] A repeat after the sort returns the sorted item and puts nothing back into the buffer.
- [ ] Notes without a key are never taken for repeats.
- [ ] Of many holders that reserve one item at the same moment, exactly one gets it.
- [ ] Nobody but the holder changes or sorts a reserved item, and the error names the time.
- [ ] After the time has run out another holder gets the item, and the first can no longer sort it.
- [ ] A release by somebody else changes nothing.
- [ ] Reserving a sorted item gives a `*SortedError`, and one that is not there `ErrNotFound`.

Beside the contract:

- [ ] `internal/buffer`: a version 1 file with open, waiting and sorted items opens after the
      upgrade with all of them, also when several processes open it at once.
- [ ] `internal/buffer`: a note repeated after its item was sorted and brought back finds that item.
- [ ] `internal/loop`: two sends of one item at the same moment reach the home once; a send that
      failed can be repeated at once.
- [ ] The scenario tests pass unchanged.

## Known limits, to settle in a later step

- **A session that dies between the send and the record.** The reservation runs out, the item is
  still in the inbox, and a second send makes a second entry. The GitHub home can find its own issue
  after a lost answer; the Markdown home cannot. Step 3 should at least say that an earlier send
  never reported back.
- **`--placed` is not covered.** With Linear or another tool the agent creates the entry itself and
  tells tq afterwards, so two sessions can both create it. tq would need a way to reserve an item
  before the agent starts.
- **Lost answers of other calls** (step 2). A repeated `Sort` finds the item sorted by itself, which
  `loop.Send` reports as a failure today. A repeated `Ask` returns nothing, so that session is not
  asked.
- **A note that waits for the network has no number** (step 3): the server gives out B-1, B-2 and so
  on, so `tq add` cannot print one while it is offline.
