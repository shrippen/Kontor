-- Record: who is signed in. token is the SHA-256 of the cookie, so a copy
-- of the database lets no one in. The password's hash is in meta.
CREATE TABLE sessions (
    token   TEXT PRIMARY KEY,
    created INTEGER NOT NULL -- s since 1970
) WITHOUT ROWID;
