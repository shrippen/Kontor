-- Catalogue: each album's plain lyrics (.txt, which Navidrome shows): how
-- many are the only lyrics of their track and become .lrc, and how many
-- are spare beside a .lrc or of no track (Y-06). Each scan that ends well
-- writes it anew.
CREATE TABLE plain (
    folder  TEXT PRIMARY KEY,
    convert INTEGER NOT NULL,
    spare   INTEGER NOT NULL
) WITHOUT ROWID;
