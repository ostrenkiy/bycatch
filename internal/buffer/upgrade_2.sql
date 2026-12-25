-- Bycatch buffer schema, from version 1 to 2: copies of sorted items.
--
-- Sorting empties the text of an item. Where its home does not have the text for certain
-- yet, or the sort may have been a mistake, a copy of it stays here for a while. The rows
-- of the other tables are left as they are.
CREATE TABLE kept (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,   -- never reused: an old id finds nothing
  item      INTEGER NOT NULL UNIQUE REFERENCES item(id),
  -- the text, empty again once it is back in the item
  title     TEXT NOT NULL,
  why       TEXT NOT NULL,
  done_when TEXT NOT NULL,
  target    TEXT NOT NULL,
  answer    TEXT NOT NULL,
  -- how the item was sorted, which the item itself forgets when it comes back
  outcome   TEXT NOT NULL,
  pointer   TEXT NOT NULL,
  sorted_at INTEGER NOT NULL,
  trace     TEXT NOT NULL,                       -- how to look for it; not read here
  until     INTEGER NOT NULL,                    -- how long to keep it at most
  missed_at INTEGER,                             -- when it was first not found
  back      TEXT NOT NULL DEFAULT ''             -- why the item is in the buffer again
);
