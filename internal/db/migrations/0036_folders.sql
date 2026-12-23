-- Catalogue: the files of the library's folders without music, for the page
-- that shows the folders (S-04). An empty folder has one row without a name,
-- as has each folder with something hidden or unfinished: unread is 1 then.
-- Each scan that ends well writes it anew, as it does the next one.
CREATE TABLE bare_files (
    folder TEXT NOT NULL,
    name   TEXT NOT NULL,
    size   INTEGER NOT NULL,
    unread INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;

-- Catalogue: the files that are neither music nor belong to it.
CREATE TABLE foreign_files (
    folder TEXT NOT NULL,
    name   TEXT NOT NULL,
    size   INTEGER NOT NULL,
    PRIMARY KEY (folder, name)
) WITHOUT ROWID;
