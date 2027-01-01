-- Record: keys and passwords of other services the owner entered on the page of
-- the settings, by the name of the environment variable that goes before them.
-- Encrypted (package crypto) with KONTOR_SECRET_KEY, which is never in here.
CREATE TABLE secrets (
    name   TEXT PRIMARY KEY, -- "KONTOR_LASTFM_KEY"
    sealed BLOB NOT NULL
) WITHOUT ROWID;
