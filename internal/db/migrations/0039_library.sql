-- Record: the library a change belongs to (G-01), by its name in kontor.yaml:
-- the same folder means another place in each. '' is the music, which has no
-- name there and was the only library so far.
ALTER TABLE changes ADD COLUMN library TEXT NOT NULL DEFAULT '';
