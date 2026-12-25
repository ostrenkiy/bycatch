# A clean-up says what rests only on a comment

2026-12-25 · Owner: ostrenkiy

Of 120 tasks of public projects that Claude judged by their texts alone, it wanted to close 14, and 3 of them wrongly. Each time a comment had
said that the matter was solved. The owner said yes to showing in the message what a closing rests on (issue 270).

The details were chosen by Claude and can be changed later:

- **A change that closes tasks has to say it:** `"proof"` is `code`, `decision` or `comment`. Without it there is no message.
- **`comment` is marked in the message** and in the list behind it: "Only a comment says so." The other two get no mark, so that it stands out.
- **It is for a whole change.** The guide asks the agent to put what rests on a comment into a change of its own.
- What moves or is joined with another task needs none: it is still there.
- An answer to a message from before this change is still taken.

**What this does not do.** Bycatch reads no code and cannot see whether the word is true. It was not tried with real sessions yet.
