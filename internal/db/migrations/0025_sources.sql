-- Record: the address the owner bought or loaded an album of the inbox
-- from (W-02). name is its folder without the lane, so the address stays
-- with the album when it moves to another lane, and comes back with it
-- from the trash.
CREATE TABLE sources (
  name TEXT PRIMARY KEY,
  url  TEXT NOT NULL
);
