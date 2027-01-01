-- Catalogue: the check reads finer now: what lacks only the last moment, and
-- FLAC with bytes or samples to spare, are no damage. Their size and time stay,
-- so nobody would check them again: again = 1 has the next check read them.
-- Until then they count as damaged, as a damaged album must not pass as whole.
ALTER TABLE checked ADD COLUMN again INTEGER NOT NULL DEFAULT 0;

UPDATE checked SET again = 1 WHERE damage IN ('cut', 'holed');
