# An inbox is copied before an update changes it

2026-12-25 · Owner: ostrenkiy

ostrenkiy agreed on 2026-12-25 (issue 144) that nobody has to copy an inbox by hand before an update, and that a
confirmed note survives a power failure.

Chosen by Claude while building it, not yet confirmed:

- **No copy, no update.** On a full disk the inbox stays as it is and Bycatch says why. The older version still works.
- **SQLite makes the copy, inside the lock of the update.** A copy of the file alone misses what is still in the
  write-ahead log, and between a copy and the update another session could add a note.
- **The newest three stay,** in `copies` beside the inbox. Formats change rarely, so three reach back a long way.
- **The copies keep the text of items sorted since,** also of dropped ones, which otherwise goes after 14 days. Erasing
  it there would mean changing the copy. The guide says so.
- **Going back is done by hand,** in three steps in the guide. A command for it can come when somebody needs it.
- **Every note waits for the disk.** On the Linux machine it was built on, noting took 0.34 ms in place of 0.14 ms. Disks of
  laptops can be much slower, a Mac above all, because `fullfsync` empties the disk's own memory too. Windows and
  macOS are not measured yet.

## What was tried

An inbox of v0.4.0 with a dropped item was opened with this program and noted into, then its copy was put back: the real
v0.4.0 opened it with what it had held.
