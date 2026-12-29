-- Catalogue: what Audible said of the series of the shelf, asked again after a
-- week (#372). series is its name as the books share it.
CREATE TABLE series_asked (
    library TEXT NOT NULL,
    series  TEXT NOT NULL,
    asked   INTEGER NOT NULL, -- s since 1970
    answer  TEXT NOT NULL,    -- JSON; '' without one
    failed  TEXT NOT NULL,    -- why the last ask failed, or ''
    PRIMARY KEY (library, series)
) WITHOUT ROWID;
