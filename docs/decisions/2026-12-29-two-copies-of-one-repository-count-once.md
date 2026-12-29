# Two copies of one repository count once

2026-12-29 · Owner: ostrenkiy

A cloud session starts in the folder above its repositories. With one repository there it gets the whole brief. With several it gets one row of counts for each, because the briefs together would be too long.

A repository that was renamed can be there twice, under both names, with one inbox. Each session then saw "3 waiting" two times and not one title, did not hear where decisions are kept, and could be asked about the same note twice.

Chosen by Claude, and easy to change:

- **Repositories with the same project on the same server count as one,** the first by name. The other one is not mentioned.
- **Only if both are on the loop or both are not.** A copy without the rules file does not hide the one that has it.
- **The connector says where to look.** Asked only with an address that has no inbox, it answers that a file `.bycatch.toml` in the repository can name another one. It still doesn't list the names of the account's projects,
  so that a foreign repository learns nothing.
- **The price:** where two copies have different rules files, only those of the first count for the hooks above them.
