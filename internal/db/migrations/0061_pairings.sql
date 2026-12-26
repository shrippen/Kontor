-- Record: which file of an inbox folder is which track of a release, as the
-- owner set it by hand (E-08). data is model.Pairing as JSON.
CREATE TABLE pairings (
    folder TEXT PRIMARY KEY,
    data   TEXT NOT NULL
) WITHOUT ROWID;
