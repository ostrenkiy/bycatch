# Corpus: a report on public backlogs

`corpus/report/` holds a report draft on 765 public backlogs and the numbers behind it, from December 2026. It was measured with
`bycatch health`. That check is [removed](../docs/decisions/2026-12-26-the-health-check-is-removed.md), and with it the tools that ran it over
many repositories. To repeat a number of the draft, check out v0.8.0, whose `corpus/README.md` says how and what to look at before believing
one. The duplicate benchmark is in v0.6.0.

Keep `corpus/local/` where it exists: it is not in git, and its labels can't be made again without reading every pair again. It holds other
people's backlog content, so it stays out of git. Only statistics that name no repository, project or person are ever committed, and
nothing is published without the owner's word.
