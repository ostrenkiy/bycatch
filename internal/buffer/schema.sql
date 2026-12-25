-- Bycatch buffer schema, version 1. This file does not change any more: a later version is a step
-- of its own (upgrade_N.sql), which files that hold this one go through.
--
-- The buffer is a file of its own beside the project's store, which keeps schema
-- version 1 of its own: an older binary goes on working next to this one, and no
-- migration touches a task. The two files share nothing but their directory.
--
-- Time is stored as unix seconds (INTEGER), NULL where nothing happened yet. Order is
-- decided by id, never by a timestamp.

-- One leftover. It is in the buffer while outcome is '', and sorted after. Sorting
-- empties the text columns: the home has the content, the buffer keeps where it went.
CREATE TABLE item (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,   -- never reused; printed as B-<id>
  title      TEXT NOT NULL DEFAULT '',
  why        TEXT NOT NULL DEFAULT '',
  kind       TEXT NOT NULL DEFAULT '',            -- a kind of the rules file, once given
  waits      INTEGER NOT NULL DEFAULT 0 CHECK (waits IN (0, 1)),  -- waits for a person
  -- what a send needs, kept so that a failed send is repeated without saying it again
  owner      TEXT NOT NULL DEFAULT '',
  done_when  TEXT NOT NULL DEFAULT '',
  target     TEXT NOT NULL DEFAULT '',            -- the doc a fact goes to
  answer     TEXT NOT NULL DEFAULT '',            -- what a person answered
  -- who noted it, and when
  actor      TEXT NOT NULL,
  session    TEXT NOT NULL,
  noted_at   INTEGER NOT NULL,
  asked_at   INTEGER,                             -- when its session was asked to sort it
  -- the last send that failed
  failure    TEXT NOT NULL DEFAULT '',
  failed_at  INTEGER,
  -- how it left
  outcome    TEXT NOT NULL DEFAULT ''
             CHECK (outcome IN ('', 'done', 'sent', 'placed', 'dropped')),
  pointer    TEXT NOT NULL DEFAULT '',
  sorted_at  INTEGER
);

-- The items in the buffer: what every brief and every Stop hook reads.
CREATE INDEX item_open ON item(id) WHERE outcome = '';

-- One row for each session that closed, with how many of its items it left behind.
CREATE TABLE session_end (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session    TEXT NOT NULL,
  actor      TEXT NOT NULL,
  reason     TEXT NOT NULL DEFAULT '',
  ended_at   INTEGER NOT NULL,
  items_left INTEGER NOT NULL
);
