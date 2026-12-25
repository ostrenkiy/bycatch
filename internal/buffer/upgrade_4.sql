-- Bycatch buffer schema, from version 3 to 4: whose key a note and an answer came with.
--
-- Only columns with a default are added: every row stays as it is. What came before, and
-- what is noted without a server, has no key.
ALTER TABLE item ADD COLUMN noted_by  TEXT NOT NULL DEFAULT '';   -- the name of the key of the note
ALTER TABLE item ADD COLUMN answer_by TEXT NOT NULL DEFAULT '';   -- the name of the key of the answer
