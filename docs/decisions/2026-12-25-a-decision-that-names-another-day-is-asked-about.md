# A decision that names another day is asked about

2026-12-25 · issue 258 · the shape chosen while building, by the agent

In the test with Linear, Notion and Jira, 14 of 15 decision files got the day they were sorted, although the note
named an earlier one. Opus, Sonnet and Haiku did the same. `--date` was there, and nothing asked for it.

So `bycatch sort ID --send` stops for a decision whose title, reason or answer names an earlier day, and nothing is
written until the call says `--date DAY`. Where the agent makes the entry in a tool, the send says the day with the
rest and does not stop.

Not chosen:

- **Take the day from the words.** It can be the day of an outage or of a meeting, and nobody would see the mistake.
- **Take the day the note was made.** The owner decided on 2026-12-22 that the day of the sort counts unless `--date`
  says otherwise, and in the test all notes were made on the day of the sort anyway.
- **Ask about every decision.** Most are sorted on the day they are made.

What it does not see: "yesterday", "last Tuesday", month names in other languages than English, and 3/4/2026, which
is another day in another country. Those get the day of the sort, as before. A decision that waited for a person's
yes is asked about when it is sent, because the inbox does not keep a day with a prepared item.

Tried with nine fresh agents on Windows, three each with Opus 5.6, Sonnet 5.6 and Haiku 5.5: 27 of 27 decision files
got the right day, also where the note named the day of an outage and the decision was made today.
