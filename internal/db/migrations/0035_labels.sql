-- Record: labels and series are watched like artists (B-05); artist_id then
-- is the ID of the label or series.
ALTER TABLE watched ADD COLUMN kind TEXT NOT NULL DEFAULT 'artist'; -- or "label", "series"

-- Catalogue: whose a release of a label or series is, "" for an artist's own.
ALTER TABLE discography ADD COLUMN artist TEXT NOT NULL DEFAULT '';

-- Catalogue: what an ID was watched as, for its page once it is not, and
-- whether its list was cut short. asked is 0 if it never was.
ALTER TABLE discography_asked ADD COLUMN kind TEXT NOT NULL DEFAULT 'artist';
ALTER TABLE discography_asked ADD COLUMN list TEXT NOT NULL DEFAULT 'whole'; -- or "cut"
