-- Bycatch buffer schema, from version 2 to 3: notes that are sent again, and reservations.
--
-- Only columns with a default are added: every row stays as it is. A note from before has
-- no key and is no repeat of another; nothing is reserved.
ALTER TABLE item ADD COLUMN note_key   TEXT NOT NULL DEFAULT '';   -- the sender's id for the note; outlives the text
ALTER TABLE item ADD COLUMN held_by    TEXT NOT NULL DEFAULT '';   -- who has reserved the item
ALTER TABLE item ADD COLUMN held_until INTEGER;                    -- until when, in unix milliseconds

CREATE UNIQUE INDEX item_note_key ON item(note_key) WHERE note_key <> '';
