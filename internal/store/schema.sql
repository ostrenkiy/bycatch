-- tq store schema, version 1.
--
-- Naming rule: singular names are internal tables; plural names are the documented,
-- stable views that `tq query` users may rely on (see the bottom of this file).
--
-- Time is stored as unix seconds (INTEGER). Views expose ISO-8601 UTC text.
-- Derived state (ready, blocked, waiting, stuck, goal) is never stored: it is computed
-- by the views below, so closing a blocker or a last child needs no follow-up write.
-- Expired claims are released by the application (core.Sweep) at the start of every
-- command, so a stored status of 'active' always means "claimed and not expired".

CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
) WITHOUT ROWID;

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
  claim_ttl      INTEGER,                           -- seconds; renewals extend by this much
  claim_expires  INTEGER,
  -- result, both set by `done`
  outcome        TEXT,
  evidence       TEXT,
  closed_by      TEXT,                              -- session that ran `done` or `cancel`
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL,
  closed_at      INTEGER,
  CHECK ((status = 'active') = (claim_session IS NOT NULL))
);
CREATE INDEX task_status   ON task(status, priority, created_at, id);
CREATE INDEX task_parent   ON task(parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX task_claim    ON task(claim_session) WHERE claim_session IS NOT NULL;
CREATE INDEX task_expiry   ON task(claim_expires) WHERE claim_expires IS NOT NULL;
CREATE INDEX task_closed   ON task(closed_at) WHERE closed_at IS NOT NULL;
CREATE INDEX task_created  ON task(created_at);

-- done-when: one or more checkable criteria, in order.
CREATE TABLE criterion (
  task_id INTEGER NOT NULL REFERENCES task(id),
  pos     INTEGER NOT NULL,
  text    TEXT NOT NULL,
  PRIMARY KEY (task_id, pos)
) WITHOUT ROWID;

-- labels (routing), paths (files or areas touched), keywords (synonyms for search),
-- aliases (titles of reports merged into this task; searchable, shown as "also reported as").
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
  CHECK (src <> dst)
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

CREATE TABLE question (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id         INTEGER REFERENCES task(id),
  kind            TEXT NOT NULL DEFAULT 'question'
                  CHECK (kind IN ('question','problem','approval')),
  text            TEXT NOT NULL,
  status          TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','answered')),
  answer          TEXT,
  resolution      TEXT CHECK (resolution IN ('answered','withdrawn','closed')),
  source          TEXT NOT NULL DEFAULT 'asked'
                  CHECK (source IN ('asked','retry_cap')),   -- retry_cap: raised by the tool
  asked_actor     TEXT NOT NULL,
  asked_kind      TEXT NOT NULL,
  asked_session   TEXT NOT NULL DEFAULT '',
  asked_at        INTEGER NOT NULL,
  answered_actor  TEXT,
  answered_for    TEXT,
  answered_at     INTEGER,
  CHECK ((status = 'answered') = (answered_at IS NOT NULL))
);
CREATE INDEX question_open ON question(status, task_id);
CREATE INDEX question_task ON question(task_id, id) WHERE task_id IS NOT NULL;

-- Every change, with actor, session and time. Digest, grooming and audit read from here.
-- `data` is a JSON object; for cancel and merge it holds what `reopen` needs to undo them.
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
  data        TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX event_task ON event(task_id, id) WHERE task_id IS NOT NULL;
CREATE INDEX event_op   ON event(op, at);
CREATE INDEX event_at   ON event(at);

-- Pairs filed as separate tasks although the duplicate check found a strong match
-- (`add --new`). Grooming reports a pair until it is merged, linked as related, or one closes.
CREATE TABLE suspect (
  task_id  INTEGER NOT NULL REFERENCES task(id),   -- the later task
  other_id INTEGER NOT NULL REFERENCES task(id),   -- the earlier task it resembles
  score    REAL NOT NULL,
  at       INTEGER NOT NULL,
  PRIMARY KEY (task_id, other_id)
) WITHOUT ROWID;

-- Full-text search. Maintained by the application whenever searchable fields change:
-- one row per task (rowid = task.id) and one per lesson (rowid = note.id).
-- These two tables are public for `tq query`:  ... WHERE task_search MATCH 'flaky login'
CREATE VIRTUAL TABLE task_search USING fts5(
  title, why, tags,
  tokenize = 'porter unicode61 remove_diacritics 2'
);
CREATE VIRTUAL TABLE lesson_search USING fts5(
  body, tags,
  tokenize = 'porter unicode61 remove_diacritics 2'
);

------------------------------------------------------------------------------------------
-- Documented views (the stable read interface for `tq query`).
------------------------------------------------------------------------------------------

-- Effective priority (rule 3): a task inherits the most urgent priority among its
-- ancestors and the tasks it blocks, transitively. Urgency flows from a live task to
-- its live children and to its live blockers, and only where it is an improvement.
CREATE VIEW task_urgency AS
WITH RECURSIVE flow(id, p) AS (
  SELECT id, priority FROM task WHERE status IN ('open','active') AND priority < 3
  UNION
  SELECT c.id, f.p
    FROM flow f JOIN task c ON c.parent_id = f.id
   WHERE c.status IN ('open','active') AND c.priority > f.p
  UNION
  SELECT b.id, f.p
    FROM flow f JOIN link l ON l.kind = 'blocks' AND l.dst = f.id
                JOIN task b ON b.id = l.src
   WHERE b.status IN ('open','active') AND b.priority > f.p
)
SELECT id, MIN(p) AS p FROM flow GROUP BY id;

-- One row per task with its derived state. `state` is one of:
--   done, canceled, active,
--   stuck        open; the retry cap raised a problem that is still unanswered
--   waiting      open; has an open question
--   blocked      open; has a blocker that is not closed
--   goal         open; has children that are not closed
--   no-criteria  open; nothing else in the way but no done-when criteria
--   ready        open and claimable (rule 1)
CREATE VIEW tasks AS
SELECT
  t.id                                   AS id,
  'T-' || t.id                           AS ref,
  t.title                                AS title,
  t.why                                  AS why,
  t.status                               AS status,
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
    WHEN EXISTS (SELECT 1 FROM task c
                  WHERE c.parent_id = t.id AND c.status IN ('open','active'))
      THEN 'goal'
    WHEN NOT EXISTS (SELECT 1 FROM criterion k WHERE k.task_id = t.id)
      THEN 'no-criteria'
    ELSE 'ready'
  END                                    AS state,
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
  datetime(t.claimed_at, 'unixepoch')    AS claimed_at,
  datetime(t.claim_expires, 'unixepoch') AS claim_expires_at,
  t.outcome                              AS outcome,
  t.evidence                             AS evidence,
  t.closed_by                            AS closed_by,
  datetime(t.created_at, 'unixepoch')    AS created_at,
  datetime(t.updated_at, 'unixepoch')    AS updated_at,
  datetime(t.closed_at, 'unixepoch')     AS closed_at
FROM task t LEFT JOIN task_urgency u ON u.id = t.id;

-- The ready queue in hand-out order (rule 3): effective priority, then age.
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
       datetime(created_at, 'unixepoch') AS created_at
FROM note WHERE kind <> 'lesson';

CREATE VIEW lessons AS
SELECT n.id AS id, 'L-' || n.id AS ref, n.lesson_kind AS kind, n.body AS body,
       n.task_id AS task, n.superseded_by AS superseded_by,
       (SELECT group_concat(value, ', ') FROM note_tag g WHERE g.note_id = n.id AND g.kind = 'keyword') AS keywords,
       (SELECT group_concat(value, ', ') FROM note_tag g WHERE g.note_id = n.id AND g.kind = 'label')   AS labels,
       (SELECT group_concat(value, ', ') FROM note_tag g WHERE g.note_id = n.id AND g.kind = 'path')    AS paths,
       n.actor AS actor, n.session AS session,
       datetime(n.created_at, 'unixepoch') AS created_at
FROM note n WHERE n.kind = 'lesson';

CREATE VIEW questions AS
SELECT id, 'Q-' || id AS ref, task_id AS task, kind, text, status, answer, resolution, source,
       asked_actor, asked_kind, asked_session,
       datetime(asked_at, 'unixepoch') AS asked_at,
       answered_actor, answered_for,
       datetime(answered_at, 'unixepoch') AS answered_at
FROM question;

CREATE VIEW events AS
SELECT id, datetime(at, 'unixepoch') AS at, actor, actor_kind, session, op,
       task_id AS task, question_id AS question, note_id AS note, data
FROM event;
