# The last message holds the whole answer

2026-12-28 · Owner: ostrenkiy

An agent that had sent its answer and then looked back was told to repeat it in at most five lines
([decision of 2026-12-25](2026-12-25-the-last-message-begins-with-the-answer.md)). What the person had asked for could be missing from that message: a list to pass on, a text to copy, phone numbers. Many people read only
the last message, in a notification or on a phone (issue 411).

Chosen by Claude, not yet confirmed:

- **Bycatch's work comes before the answer.** How that is brought about is in [the decision on the question](2026-12-28-the-question-comes-before-the-answer.md).
- **If the answer was sent already, it comes again whole.** Then it stands there twice, which people disliked before. A missing list is worse than one that comes twice, and with the first point it should be rare.
- **The last message never points to one above it.**
- **After the look back the next thing is the answer itself,** and not a line that says it is coming. Agents write such lines without Bycatch too, and a turn can end with one.
- **The hook at the end of a turn does not look for such a line.** It cannot tell one from a short answer without reading the language, and asking after each short answer would bring the second message back.

A first version told every session to look back "before you write the person an answer". Agents then looked back in the middle of the work, and one ended its turn without an answer. With "when your work is done" in front of it no answer was missing any more.
