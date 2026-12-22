-- Record: whether a copy step removes the pictures embedded in the file
-- (E-18): "drop", or empty to keep them.
ALTER TABLE steps ADD COLUMN images TEXT NOT NULL DEFAULT '';
