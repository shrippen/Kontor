-- Record: the tokens of the HTTP API (A-13). hash is the SHA-256 of the
-- token, so a copy of the database lets no one in.
CREATE TABLE api_tokens (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    name    TEXT NOT NULL,
    hash    TEXT NOT NULL UNIQUE,
    created INTEGER NOT NULL -- s since 1970
);
