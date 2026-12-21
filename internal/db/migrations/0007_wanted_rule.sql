-- Catalogue: the condition of the special rule an album escaped, when it
-- lies where the general rule wants it, e.g. a soundtrack beside its
-- artist; "" otherwise. The maintenance page lists these apart (L-09).
ALTER TABLE wanted ADD COLUMN rule TEXT NOT NULL DEFAULT '';
