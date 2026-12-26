# Words of a chat stay off a server until somebody switches them on

2026-12-26 · Owner: ostrenkiy

ostrenkiy decided on 2026-12-26, on a card: the last request, the agent's last sentence and the five lines of code that a note can
keep go to a server only if somebody switches it on. Until then they went along by default. Only the guide to a server of
one's own said so, and nothing at sign-in did. This replaces that point of
[an item keeps where it was noticed](2026-12-25-an-item-keeps-where-it-was-noticed.md).

Chosen by Claude while building it, not yet confirmed:

- **The switch is a key of its own, `lines_on_server = true` under `[buffer]`.** `origin = "lines"` stands in every file that
  `bycatch init` wrote, so it is nobody's choice. In an inbox on the computer nothing changes.
- **It holds for every server,** the shared service and one of your own. A second default would have to be explained.
- **Branch, commit and file names still go along.** Without them a note cannot be found again on another computer.
- **`bycatch move` leaves the words behind,** also where the key is set. It moves many projects at once and reads none of
  their files. The notes on the computer keep them.
- **Signing in says what goes to the server,** in two sentences, before the first note goes there.
- **What lies on a server already is not touched.** It goes when the note is sorted.
