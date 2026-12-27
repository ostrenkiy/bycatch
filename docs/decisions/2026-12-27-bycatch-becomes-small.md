# Bycatch becomes small, and five functions go

2026-12-27 · Owner: ostrenkiy

Bycatch stays free and open source, as a small tool. What a coding agent does well without it goes out, so that what is left is easy to learn and to keep working.
ostrenkiy chose five functions, and each goes in a pull request of its own:

1. **The night shift** (`bycatch night`): Claude and Codex run tasks on a schedule themselves.
2. **The panel** beside the chat.
3. **The weekly picture** and its summary.
4. **Old notes shown at a file** that an agent opens.
5. **The test and the advice for places.** An agent can ask one question instead: where do your tasks live?

What stays: wishes and decisions kept on every computer and in the cloud, the line with the number in the net, the look back, the clean-up on
request and on a schedule, and the easy setup with its way out.

Chosen by Claude, can be changed later:

- **What people have keeps working.** The format of the inbox does not change, so older versions and the server read it as before. A rules file
  with `[night]` is still read, and the section does nothing.
- **A draft that the night shift left stays visible** in the lists and in the item, until the item is settled.
- **`bycatch night` answers that it is gone** and tells a run to stop, because a schedule in an agent app may still start it with nobody there.
- **Without the panel, `/net` only says the count** and brings the line above the prompt back; `/net off` hides it.
- **The hook on a file stays**, because the reminder in a long session hangs on it, and because Codex ties its trust to the hook. `bycatch add` still
  shows older notes about the same file, so that nothing is noted twice.
- **`bycatch homes` stays as a plain list** of where each kind goes. The list of known tools is gone with the advice, because every tool works by its name
  in words. `homes --test` and `homes --with` say that they are gone.

**Getting it back:** v0.8.0 is the last version with all five.
