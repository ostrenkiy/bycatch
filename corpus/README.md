# Corpus runs

`go run ./corpus/run` runs the health check (`tq health`) over a list of public
repositories. It is how the numbers of the report are produced.

```
go run ./corpus/run -list corpus/local/repos.tsv -out corpus/local/run-1
```

- **The list** has one repository per line: the store (`backlogmd`), a tab, `owner/name`.
  Further columns are ignored.
- **Clones** are shallow and sparse: one commit, and only the backlog folders are checked
  out. They are made without hooks, prompts or large-file downloads, with a pause between
  two of them.
- **Disk**: a clone is the backlog folders of one commit, a few megabytes for a large
  backlog. Clones are kept and reused by the next run; `-discard` deletes each one as soon
  as its result is written.
- **Ages** are counted to the day of each repository's last commit.
- **Results**: `repos/NNN.json` is the full report of one repository, `summary.tsv` one
  line per repository, `aggregate.json` the median, quartiles and range of each rate
  across the repositories that are large enough to count (by default at least 20 items
  and 10 open ones).

What stays out of git: everything under `corpus/local/` — the lists, the clones and the
per-repository results. They hold other people's backlog content and the names of their
repositories. Only derived statistics that name no repository, project or person are ever
committed, and nothing is published without the owner's word.
