# Finding candidate repositories

`find.py` lists public GitHub repositories that keep a backlog with a given tool, so that
`corpus/run` can be pointed at them. It only reads the GitHub API through the authenticated
`gh` command (code search, then GraphQL); it clones nothing and writes nothing to GitHub.

```
python3 corpus/find/find.py                    # all stores
python3 corpus/find/find.py --store beads      # one store (repeatable)
python3 corpus/find/find.py --refresh          # ask the API again instead of using the cache
```

- **Output**: `corpus/local/candidates.tsv`, one row per (store, repository), including the rows
  that do not qualify (`qualifies`, `why_not`), so the filter can change without searching
  again. The file is written as soon as each store is done; a run replaces the rows of the
  stores it ran and keeps the others. The first two
  columns are what `corpus/run -list` reads. `corpus/local/candidates-method.md` is regenerated
  with the queries, dates, hit counts, limits hit, filter and rank rule.
- **Cache**: every API answer goes to `corpus/local/search-cache/` (gzip JSON, keyed by the
  request). A rerun makes no calls for what is cached, and an interrupted run resumes where it
  stopped. Delete the folder or pass `--refresh` for fresh data.
- **Pace**: code search allows 10 requests a minute, so a full search takes an hour or more;
  the script waits between calls and backs off on 403/429. A query with more than 1,000 hits
  is split into file-size ranges until every part fits under the cap; parts that cannot be
  split further are counted in the method file as unreachable.
- **Local settings**: `corpus/local/find-config.json` names the tools' own repositories
  (`own_tool`), any repositories to add by hand (`extra_repos`), and the backlog folder to
  assume for them (`default_roots`), each keyed by store. Names of repositories stay there and
  in the outputs, never in the script.

## Adding a store

Add one entry to `STORES` at the top of `find.py`:

- `name` (the `store` column) and `tool` (its human name);
- `queries`: `(id, code-search query)` pairs that hit files only this tool writes, in run
  order: queries that hit one file per repository (config files) first, queries that list every
  item file last (the method file reports how many repositories each one added);
- `root_re`: a regex over a hit's path whose group `root` is the backlog folder;
- `count`: `kind: "files"` with `open`, `closed` (and `other`) subfolders and a `name_re` for
  item files, or `kind: "lines"` with `files` (the first present is counted by lines) and
  optional `dirs`; `report_re` picks the data files listed in `beads_files`;
- `min_items`.

Then run `python3 corpus/find/find.py --store NAME`.
