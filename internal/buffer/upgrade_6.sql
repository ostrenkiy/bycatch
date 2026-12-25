-- Bycatch buffer schema, from version 5 to 6: where a note came from, a lasting id for each
-- item, the night shift, and which programs can still use the file.
--
-- Only columns with a default are added. The one thing that changes in a row from before is
-- its key, where it had none.

-- Where the item was noticed. These outlive the sort, like who noted it and when.
ALTER TABLE item ADD COLUMN branch       TEXT NOT NULL DEFAULT '';  -- without refs/heads/
ALTER TABLE item ADD COLUMN commit_id    TEXT NOT NULL DEFAULT '';  -- what the working tree stood on
ALTER TABLE item ADD COLUMN files        TEXT NOT NULL DEFAULT '';  -- what it is about, one to a line: PATH or PATH:LINE
ALTER TABLE item ADD COLUMN seen_session TEXT NOT NULL DEFAULT '';  -- where another session noticed it than noted it
ALTER TABLE item ADD COLUMN seen_at      INTEGER;                   -- and when

-- Text, which leaves with the rest of it. A locked note has everything that can be read about it
-- in `sealed`, branch, commit and files too, and a title that gives nothing away, which older
-- programs show. Nothing locks a note yet.
ALTER TABLE item ADD COLUMN lines  TEXT NOT NULL DEFAULT '';        -- a few lines from around it
ALTER TABLE item ADD COLUMN sealed TEXT NOT NULL DEFAULT '';        -- the locked text; '' for an open note
ALTER TABLE kept ADD COLUMN lines  TEXT NOT NULL DEFAULT '';
ALTER TABLE kept ADD COLUMN sealed TEXT NOT NULL DEFAULT '';

-- When a person's answer or yes arrived, by the clock of the machine that has the file.
ALTER TABLE item ADD COLUMN answered_at INTEGER;

-- The key of an item is its id beyond this file: the number is the same in the files of two
-- computers. `former` is the number it had in another file that it came from.
UPDATE item SET note_key = lower(hex(randomblob(16))) WHERE note_key = '';
ALTER TABLE item ADD COLUMN former TEXT NOT NULL DEFAULT '';

-- The night shift: a person lets an item be worked on while nobody watches, a run takes it, and
-- says what came of it. All four leave with the sort.
ALTER TABLE item ADD COLUMN night_state TEXT NOT NULL DEFAULT ''
  CHECK (night_state IN ('', 'let', 'taken', 'draft', 'failed'));
ALTER TABLE item ADD COLUMN night_by    TEXT NOT NULL DEFAULT '';  -- the person who said yes
ALTER TABLE item ADD COLUMN night_at    INTEGER;                   -- when they did; once it is taken, when that was
ALTER TABLE item ADD COLUMN night_note  TEXT NOT NULL DEFAULT '';  -- where the draft is, or why there is none

-- The oldest version of this schema whose programs can read and write the file. A step that they
-- could go wrong with sets it to its own number: one that renames or removes something, or adds a
-- text that a sort has to erase.
CREATE TABLE format (readable_from INTEGER NOT NULL);
INSERT INTO format VALUES (6);
