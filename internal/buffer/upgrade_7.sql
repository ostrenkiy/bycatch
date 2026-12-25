-- Bycatch buffer schema, from version 6 to 7: the night shift. A person lets an item be worked on
-- while nobody watches, a run takes it, and says what came of it.

ALTER TABLE item ADD COLUMN night_state TEXT NOT NULL DEFAULT ''
  CHECK (night_state IN ('', 'let', 'taken', 'draft', 'failed'));
ALTER TABLE item ADD COLUMN night_by    TEXT NOT NULL DEFAULT '';  -- the person who said yes
ALTER TABLE item ADD COLUMN night_at    INTEGER;                   -- when they did; once it is taken, when that was
ALTER TABLE item ADD COLUMN night_note  TEXT NOT NULL DEFAULT '';  -- where the draft is, or why there is none

-- night_note is a text that leaves with the sort, and a program of version 6 would let it lie. None of
-- them was released.
UPDATE format SET readable_from = 7;
