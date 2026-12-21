-- Catalogue: lyrics a move left in a folder without music, and the album
-- elsewhere they belong to, with how many already lie beside a track there;
-- the maintenance page proposes moving them (S-04). Each scan that ends
-- well writes it anew.
CREATE TABLE strays (
    folder TEXT PRIMARY KEY,
    album  TEXT NOT NULL,
    lyrics INTEGER NOT NULL,
    taken  INTEGER NOT NULL
) WITHOUT ROWID;
