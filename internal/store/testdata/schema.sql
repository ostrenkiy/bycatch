-- Bycatch store schema, version 1.
--
-- Naming rule: singular names are internal tables; plural names (and task_state,
-- task_urgency, task_search, lesson_search) are the documented, stable read interface
-- that `bycatch query` users may rely on. See the bottom of this file.
--
-- Time is stored as unix seconds (INTEGER); views expose RFC 3339 UTC text. Timestamps
-- never decide order: "latest", "since" and "newest" are always decided by id.
--
-- Derived state (ready, blocked, waiting, stuck, goal) is never stored: the views compute
-- it, so closing a blocker or a last child needs no follow-up write. Expired claims are
-- released by the application at the start of every command, so a stored status of
-- 'active' always means "claimed and not expired" and the views need no notion of now.

CREATE TABLE task (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  title          TEXT NOT NULL,
  why            TEXT NOT NULL DEFAULT '',
  status         TEXT NOT NULL DEFAULT 'open'
                 CHECK (status IN ('open','active','done','canceled')),
  priority       INTEGER NOT NULL DEFAULT 2 CHECK (priority BETWEEN 0 AND 3),
  parent_id      INTEGER REFERENCES task(id),
  dup_of         INTEGER REFERENCES task(id),       -- set when merged into another task
  -- origin: who filed it, from which session, while working on which task
  origin_kind    TEXT NOT NULL CHECK (origin_kind IN ('person','agent')),
  origin_actor   TEXT NOT NULL,
  origin_for     TEXT,                              -- person named with --for
  origin_session TEXT NOT NULL DEFAULT '',
  origin_task    INTEGER REFERENCES task(id),
  -- claim: holder session and expiry (all NULL when unclaimed)
  claim_session  TEXT,
  claim_actor    TEXT,
  claimed_at     INTEGER,
  claim_ttl      INTEGER,                           -- seconds; a renewal extends by this much
  claim_expires  INTEGER,
  -- result, both set by `done`
  outcome        TEXT,
  evidence       TEXT,
  closed_by      TEXT,                              -- session that ran `done` or `cancel`
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL,
  closed_at      INTEGER,
  CHECK ((status = 'active') = (claim_session IS NOT NULL)),
  CHECK ((claim_session IS NULL) = (claim_expires IS NULL)),
  CHECK ((status IN ('done','canceled')) = (closed_at IS NOT NULL)),
  CHECK (parent_id IS NULL OR parent_id <> id),
  CHECK (dup_of IS NULL OR dup_of <> id)
);
CREATE INDEX task_status  ON task(status, priority, created_at, id);
CREATE INDEX task_parent  ON task(parent_id, status) WHERE parent_id IS NOT NULL;
CREATE INDEX task_claim   ON task(claim_session) WHERE claim_session IS NOT NULL;
CREATE INDEX task_expiry  ON task(claim_expires) WHERE claim_expires IS NOT NULL;
CREATE INDEX task_closed  ON task(closed_at) WHERE closed_at IS NOT NULL;
CREATE INDEX task_created ON task(created_at);

-- done-when: one or more checkable criteria. `pos` is assigned once and never renumbered,
-- so "drop criterion 2" means the same thing on a retry.
CREATE TABLE criterion (
  task_id INTEGER NOT NULL REFERENCES task(id),
  pos     INTEGER NOT NULL,
  text    TEXT NOT NULL,
  PRIMARY KEY (task_id, pos)
) WITHOUT ROWID;

-- labels (routing), paths (files or areas touched), keywords (synonyms for search),
-- aliases (titles of reports folded into this task; searched as alternative titles).
CREATE TABLE tag (
  task_id INTEGER NOT NULL REFERENCES task(id),
  kind    TEXT NOT NULL CHECK (kind IN ('label','path','keyword','alias')),
  value   TEXT NOT NULL,
  PRIMARY KEY (task_id, kind, value)
) WITHOUT ROWID;
CREATE INDEX tag_value ON tag(kind, value);

-- blocks: src must close before dst is ready. related: undirected, stored once with src < dst.
CREATE TABLE link (
  src  INTEGER NOT NULL REFERENCES task(id),
  dst  INTEGER NOT NULL REFERENCES task(id),
  kind TEXT NOT NULL CHECK (kind IN ('blocks','related')),
  PRIMARY KEY (kind, src, dst),
  CHECK (src <> dst),
  CHECK (kind <> 'related' OR src < dst)
) WITHOUT ROWID;
CREATE INDEX link_dst ON link(kind, dst, src);

-- Append-only notes. A lesson is a note with kind 'lesson'; it may stand alone (task_id NULL).
CREATE TABLE note (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id       INTEGER REFERENCES task(id),
  kind          TEXT NOT NULL CHECK (kind IN ('progress','handoff','decision','problem','lesson')),
  body          TEXT NOT NULL,
  lesson_kind   TEXT CHECK (lesson_kind IN ('decision','gotcha','howto')),
  superseded_by INTEGER REFERENCES note(id),        -- lessons are superseded, never edited
  auto          INTEGER NOT NULL DEFAULT 0,         -- 1 when written by the tool itself
  actor         TEXT NOT NULL,
  actor_kind    TEXT NOT NULL,
  session       TEXT NOT NULL DEFAULT '',
  created_at    INTEGER NOT NULL,
  CHECK ((kind = 'lesson') = (lesson_kind IS NOT NULL)),
  CHECK (kind = 'lesson' OR task_id IS NOT NULL)
);
CREATE INDEX note_task   ON note(task_id, id);
CREATE INDEX note_lesson ON note(kind, superseded_by) WHERE kind = 'lesson';

-- Lesson tags: keywords and labels or paths.
CREATE TABLE note_tag (
  note_id INTEGER NOT NULL REFERENCES note(id),
  kind    TEXT NOT NULL CHECK (kind IN ('label','path','keyword')),
  value   TEXT NOT NULL,
  PRIMARY KEY (note_id, kind, value)
) WITHOUT ROWID;
CREATE INDEX note_tag_value ON note_tag(kind, value);

-- A question for a person. It counts as open while status is 'open' AND its task is live
-- (or it has no task): closing a task silences its questions without touching them, and
-- reopening the task brings them back. See the open_questions view.
CREATE TABLE question (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id         INTEGER REFERENCES task(id),
  kind            TEXT NOT NULL DEFAULT 'question'
                  CHECK (kind IN ('question','problem','approval')),
  text            TEXT NOT NULL,
  status          TEXT NOT NULL DEFAULT 'open'
                  CHECK (status IN ('open','answered','withdrawn')),
  answer          TEXT,
  source          TEXT NOT NULL DEFAULT 'asked'
                  CHECK (source IN ('asked','retry_cap')),   -- retry_cap: raised by the tool
  asked_actor     TEXT NOT NULL,
  asked_kind      TEXT NOT NULL,
  asked_session   TEXT NOT NULL DEFAULT '',
  asked_at        INTEGER NOT NULL,
  answered_actor  TEXT,
  answered_for    TEXT,
  answered_at     INTEGER,
  CHECK ((status = 'open') = (answered_at IS NULL))
);
CREATE INDEX question_open ON question(status, task_id);
CREATE INDEX question_task ON question(task_id, id) WHERE task_id IS NOT NULL;
-- The retry cap never holds a task with more than one unanswered problem.
CREATE UNIQUE INDEX question_retry_cap ON question(task_id)
  WHERE source = 'retry_cap' AND status = 'open';

-- Every change, with actor, session and time. Digest, grooming and audit read from here.
-- `summary` is one readable line written with the event. `data` is a JSON object; for
-- cancel and merge it holds exactly what `reopen` needs to undo them.
CREATE TABLE event (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  at          INTEGER NOT NULL,
  actor       TEXT NOT NULL,
  actor_kind  TEXT NOT NULL,
  session     TEXT NOT NULL DEFAULT '',
  op          TEXT NOT NULL,
  task_id     INTEGER REFERENCES task(id),
  question_id INTEGER REFERENCES question(id),
  note_id     INTEGER REFERENCES note(id),
  summary     TEXT NOT NULL DEFAULT '',
  data        TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX event_task    ON event(task_id, id) WHERE task_id IS NOT NULL;
CREATE INDEX event_op      ON event(op, at);
CREATE INDEX event_at      ON event(at);
CREATE INDEX event_session ON event(session, id);

-- Pairs filed as separate tasks although the duplicate check found a strong match
-- (`add --new`). Grooming reports a pair until it is merged, linked as related, or one closes.
CREATE TABLE suspect (
  task_id  INTEGER NOT NULL REFERENCES task(id),   -- the later task
  other_id INTEGER NOT NULL REFERENCES task(id),   -- the earlier task it resembles
  score    REAL NOT NULL,
  at       INTEGER NOT NULL,
  PRIMARY KEY (task_id, other_id)
) WITHOUT ROWID;

-- Full-text search, maintained by the application whenever searchable fields change:
-- one row per task (rowid = task.id) and one per lesson (rowid = note.id). `tags` holds
-- keywords, aliases, labels and paths, space separated (store.SearchTags builds it).
-- Both tables are public for `bycatch query`:  ... WHERE task_search MATCH 'flaky OR login'
CREATE VIRTUAL TABLE task_search USING fts5(
  title, why, tags,
  tokenize = 'porter unicode61 remove_diacritics 2'
);
CREATE VIRTUAL TABLE lesson_search USING fts5(
  body, tags,
  tokenize = 'porter unicode61 remove_diacritics 2'
);

------------------------------------------------------------------------------------------
-- Documented views (the stable read interface for `bycatch query`).
------------------------------------------------------------------------------------------

-- Effective priority (rule 3): a task inherits the most urgent priority among the live
-- tasks that wait on it: its ancestors and the tasks it blocks, transitively.
-- A row exists only for a task that some live waiter makes more urgent; `p` is the
-- inherited priority. The recursion is seeded from edges that carry urgency and every
-- step names the recursive table first: CROSS JOIN pins the join order, without which
-- SQLite scans every task per row (seconds instead of milliseconds on a large store).
CREATE VIEW task_urgency AS
WITH RECURSIVE flow(id, p) AS (
  SELECT c.id, t.priority
    FROM task c INDEXED BY task_parent CROSS JOIN task t ON t.id = c.parent_id
   WHERE c.parent_id IS NOT NULL AND c.status IN ('open','active')
     AND t.status IN ('open','active') AND c.priority > t.priority
  UNION
  SELECT b.id, t.priority
    FROM link l CROSS JOIN task t ON t.id = l.dst CROSS JOIN task b ON b.id = l.src
   WHERE l.kind = 'blocks' AND t.status IN ('open','active')
     AND b.status IN ('open','active') AND b.priority > t.priority
  UNION
  SELECT c.id, f.p
    FROM flow f CROSS JOIN task c INDEXED BY task_parent ON c.parent_id = f.id
   WHERE c.status IN ('open','active') AND c.priority > f.p
  UNION
  SELECT b.id, f.p
    FROM flow f CROSS JOIN link l ON l.kind = 'blocks' AND l.dst = f.id
                CROSS JOIN task b ON b.id = l.src
   WHERE b.status IN ('open','active') AND b.priority > f.p
)
SELECT id, MIN(p) AS p FROM flow GROUP BY id;

-- Derived state per task, without the urgency computation (cheap for single lookups).
--   done, canceled, active   the stored status
--   stuck        open; the retry cap raised a problem that is still unanswered
--   waiting      open; has an open question
--   blocked      open; has a blocker that is not closed
--   goal         open; has children that are not closed
--   no-criteria  open; nothing else in the way but no done-when criteria
--   ready        open and claimable (rule 1)
CREATE VIEW task_state AS
SELECT
  t.id AS id,
  CASE
    WHEN t.status <> 'open' THEN t.status
    WHEN EXISTS (SELECT 1 FROM question q
                  WHERE q.task_id = t.id AND q.status = 'open' AND q.source = 'retry_cap')
      THEN 'stuck'
    WHEN EXISTS (SELECT 1 FROM question q WHERE q.task_id = t.id AND q.status = 'open')
      THEN 'waiting'
    WHEN EXISTS (SELECT 1 FROM link l JOIN task b ON b.id = l.src
                  WHERE l.kind = 'blocks' AND l.dst = t.id AND b.status IN ('open','active'))
      THEN 'blocked'
    WHEN EXISTS (SELECT 1 FROM task c INDEXED BY task_parent
                  WHERE c.parent_id = t.id AND c.status IN ('open','active'))
      THEN 'goal'
    WHEN NOT EXISTS (SELECT 1 FROM criterion k WHERE k.task_id = t.id)
      THEN 'no-criteria'
    ELSE 'ready'
  END AS state
FROM task t;

-- One row per task with its derived state and effective priority.
CREATE VIEW tasks AS
SELECT
  t.id                                   AS id,
  'T-' || t.id                           AS ref,
  t.title                                AS title,
  t.why                                  AS why,
  t.status                               AS status,
  s.state                                AS state,
  t.priority                             AS priority,
  COALESCE(u.p, t.priority)              AS effective_priority,
  t.parent_id                            AS parent,
  t.dup_of                               AS dup_of,
  t.origin_kind                          AS origin_kind,
  t.origin_actor                         AS origin_actor,
  t.origin_for                           AS origin_for,
  t.origin_session                       AS origin_session,
  t.origin_task                          AS origin_task,
  (t.origin_kind = 'person' OR t.origin_for IS NOT NULL) AS filed_by_person,
  t.claim_session                        AS claim_session,
  t.claim_actor                          AS claim_actor,
  strftime('%Y-%m-%dT%H:%M:%SZ', t.claimed_at, 'unixepoch')    AS claimed_at,
  strftime('%Y-%m-%dT%H:%M:%SZ', t.claim_expires, 'unixepoch') AS claim_expires_at,
  t.outcome                              AS outcome,
  t.evidence                             AS evidence,
  t.closed_by                            AS closed_by,
  strftime('%Y-%m-%dT%H:%M:%SZ', t.created_at, 'unixepoch')    AS created_at,
  strftime('%Y-%m-%dT%H:%M:%SZ', t.updated_at, 'unixepoch')    AS updated_at,
  strftime('%Y-%m-%dT%H:%M:%SZ', t.closed_at, 'unixepoch')     AS closed_at
FROM task t
JOIN task_state s ON s.id = t.id
LEFT JOIN task_urgency u ON u.id = t.id;

-- The ready queue in hand-out order (rule 3): effective priority, then age, then id.
-- The ORDER BY holds for a plain SELECT from this view; a query that joins it must
-- restate the order.
CREATE VIEW ready AS
SELECT * FROM tasks WHERE state = 'ready'
ORDER BY effective_priority, created_at, id;

CREATE VIEW blocked AS SELECT * FROM tasks WHERE state = 'blocked';
CREATE VIEW waiting AS SELECT * FROM tasks WHERE state IN ('waiting','stuck');
CREATE VIEW stuck   AS SELECT * FROM tasks WHERE state = 'stuck';
CREATE VIEW goals   AS
SELECT * FROM tasks t WHERE EXISTS (SELECT 1 FROM task c WHERE c.parent_id = t.id);

CREATE VIEW criteria AS
SELECT task_id AS task, pos, text FROM criterion ORDER BY task_id, pos;

CREATE VIEW tags AS
SELECT task_id AS task, kind, value FROM tag;

CREATE VIEW links AS
SELECT src, dst, kind FROM link
UNION ALL
SELECT id, parent_id, 'child-of' FROM task WHERE parent_id IS NOT NULL
UNION ALL
SELECT id, dup_of, 'duplicate-of' FROM task WHERE dup_of IS NOT NULL;

CREATE VIEW notes AS
SELECT id, task_id AS task, kind, body, auto, actor, actor_kind, session,
       strftime('%Y-%m-%dT%H:%M:%SZ', created_at, 'unixepoch') AS created_at
FROM note WHERE kind <> 'lesson';

CREATE VIEW lessons AS
SELECT n.id AS id, 'L-' || n.id AS ref, n.lesson_kind AS kind, n.body AS body,
       n.task_id AS task, n.superseded_by AS superseded_by,
       (SELECT group_concat(value, ', ') FROM note_tag g WHERE g.note_id = n.id AND g.kind = 'keyword') AS keywords,
       (SELECT group_concat(value, ', ') FROM note_tag g WHERE g.note_id = n.id AND g.kind = 'label')   AS labels,
       (SELECT group_concat(value, ', ') FROM note_tag g WHERE g.note_id = n.id AND g.kind = 'path')    AS paths,
       n.actor AS actor, n.session AS session,
       strftime('%Y-%m-%dT%H:%M:%SZ', n.created_at, 'unixepoch') AS created_at
FROM note n WHERE n.kind = 'lesson';

-- `open` is 1 while the question still needs a person: unanswered, and its task (if it
-- has one) is live.
CREATE VIEW questions AS
SELECT q.id AS id, 'Q-' || q.id AS ref, q.task_id AS task, q.kind AS kind, q.text AS text,
       q.status AS status,
       (q.status = 'open' AND (q.task_id IS NULL OR EXISTS (
          SELECT 1 FROM task t WHERE t.id = q.task_id AND t.status IN ('open','active')))) AS open,
       q.answer AS answer, q.source AS source,
       q.asked_actor AS asked_actor, q.asked_kind AS asked_kind, q.asked_session AS asked_session,
       strftime('%Y-%m-%dT%H:%M:%SZ', q.asked_at, 'unixepoch') AS asked_at,
       q.answered_actor AS answered_actor, q.answered_for AS answered_for,
       strftime('%Y-%m-%dT%H:%M:%SZ', q.answered_at, 'unixepoch') AS answered_at
FROM question q;

CREATE VIEW open_questions AS SELECT * FROM questions WHERE open;

CREATE VIEW events AS
SELECT id, strftime('%Y-%m-%dT%H:%M:%SZ', at, 'unixepoch') AS at, actor, actor_kind, session, op,
       task_id AS task, question_id AS question, note_id AS note, summary, data
FROM event;
