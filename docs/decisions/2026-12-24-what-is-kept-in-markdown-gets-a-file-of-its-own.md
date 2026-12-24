# What is kept in Markdown gets a file of its own

2026-12-24 · Owner: ostrenkiy

Decided by ostrenkiy on 2026-12-24, shown three ways: a file for each entry, one line for each entry in
one file, or as before. Two branches that add to one file add at the same spot, and the second merge
stops. ostrenkiy sees a file for each as the likely best practice for all knowledge kept in Markdown, so
it is what tq recommends for every such kind, and not for decisions only. One long file stays possible.

Not chosen: one line for each entry with Git's `merge=union`. It needs a setting in every project, and
people report that GitHub's merge button ignores it. As before: 10 of 87 merges in five days clashed in
`DECISIONS.md`.

Issue 14.
