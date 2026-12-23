-- Record: what happens to a new release of an artist, and in which quality
-- it is fetched (B-02).
ALTER TABLE watched ADD COLUMN mode TEXT NOT NULL DEFAULT 'tell'; -- or "fetch"
ALTER TABLE watched ADD COLUMN quality TEXT NOT NULL DEFAULT 'lossless';

-- Record: the releases handed to the downloads, so each is fetched by
-- itself only once.
CREATE TABLE news_fetched (
    group_id TEXT PRIMARY KEY,
    download INTEGER NOT NULL, -- downloads.id; that one may be deleted since
    at       INTEGER NOT NULL  -- s since 1970
) WITHOUT ROWID;

-- Catalogue: the name of an artist asked for that nothing here names.
ALTER TABLE discography_asked ADD COLUMN name TEXT NOT NULL DEFAULT '';
