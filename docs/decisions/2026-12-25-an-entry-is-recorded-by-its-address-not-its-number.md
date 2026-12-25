# An entry is recorded by its address, and not by its number

2026-12-25 · chosen while building, by the agent · issue 151, which left both ways open

`bycatch sort ID --placed BYC-3` is refused with a message that asks for the web address. The same holds for
`12`, `#12` and `owner/name#12`. A file of the repository with such a name is still recorded.

**Why.** The number alone opens nothing: a person who reads it later has to know the tool and the team. The line
that a change uses to name the entry ("Fixes BYC-3") is read off the address as well. Linear's connector returns
only the number when it makes an issue, but shows the address when the issue is read.

**What it costs.** One more call for the agent in such a tool. `#12` was recorded before and is refused now.
