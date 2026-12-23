-- Record: labels and series are watched like artists (B-05); artist_id then
-- is the ID of the label or series.
ALTER TABLE watched ADD COLUMN kind TEXT NOT NULL DEFAULT 'artist'; -- or "label", "series"

-- Catalogue: whose a release of a label or series is, "" for an artist's own.
ALTER TABLE discography ADD COLUMN artist TEXT NOT NULL DEFAULT '';
