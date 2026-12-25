-- Bycatch buffer schema, from version 4 to 5: items that wait for the yes of a person.
--
-- Only columns with a default are added: every row stays as it is. Nothing from before was
-- said yes to.
ALTER TABLE item ADD COLUMN prepared INTEGER NOT NULL DEFAULT 0; -- 1: it says all that a send needs, and waits for a yes
ALTER TABLE item ADD COLUMN approved TEXT NOT NULL DEFAULT '';   -- who said yes to sending it as it stands
ALTER TABLE item ADD COLUMN part_of  TEXT NOT NULL DEFAULT '';   -- the larger item that it belongs to
