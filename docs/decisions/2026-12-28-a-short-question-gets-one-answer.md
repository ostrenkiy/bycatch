# A short question gets one answer

2026-12-28 · Owner: ostrenkiy

Asked "What comes first?", Codex sometimes answered straight from the brief and used no tool. The question at the end of the turn then made it say the same once more. The earlier [rule for questions about the notes](2026-12-26-a-question-about-the-notes-is-answered-once.md)
looks for a command of Bycatch, and here there was none. Claude Code has the same path.

Chosen by Claude while repairing it, and easy to change:

- **One short question, a short reply and no tool bring no look back.** The question has up to 100 characters and ends with a question mark, the reply has under 500.
- **Anything more brings it, as before.** "No dark theme. What comes first?" holds a decision, and so can "We never deliver on Sundays, right?", so a second sentence or a comma is enough. A long reply can hold ideas.
- **It is put off and not spent.** The next turn that is about something else brings it, for everything since.
- **Not chosen: silence whenever no tool ran.** A wish that the person states in such a chat would be lost.

What this can cost: a wish put as one short question, which the agent answers without noting it, in a chat that ends there.

## What comes first needs a look

Tried with this repair, Codex answered "What comes first?" once in each of six chats, but from the titles alone. It named a clear bug and missed the conflict that hit more people. So the brief says, in every harness, to run `bycatch prime --overview` before the answer: it has the
reasons.

## In Codex what ran counts

In one of six more chats the agent began with `bycatch prime --overview` and was asked all the same. Bycatch looked for the command in the JavaScript with which newer versions of Codex use their tools, and it was not found there: it can stand in a variable. The same record also holds each command that ran and each
file that changed, so now these count, and the JavaScript only where a version writes nothing else down. The JavaScript of that chat was not kept. The fault was shown with Codex 0.180.0-alpha.5.1 and a program in place of the model, and the records from there are the test.

## Commands stand alone in Codex

The rules that setup writes let `bycatch prime` and others out of Codex's sandbox. They match only a command that stands alone. In most chats the agent opened the skill and ran one in the same line, before it could read there how to do it, and had to run it
again. So the brief says it, in Codex only. The first wording, "run each command alone", may have kept it from
looking at all, so it now only speaks of joining.
