-- Record: the order of the plugins, whether each is used, and its session
-- and settings, sealed with the key from the environment.
CREATE TABLE plugins (
  name    TEXT PRIMARY KEY,
  place   INTEGER NOT NULL,
  enabled INTEGER NOT NULL,
  access  BLOB
);
-- Record: what the plugins are to fetch, and what became of it.
CREATE TABLE downloads (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  plugin          TEXT NOT NULL,
  ref             TEXT NOT NULL,
  artist          TEXT NOT NULL,
  title           TEXT NOT NULL,
  barcode         TEXT NOT NULL,
  tracks          INTEGER NOT NULL,
  url             TEXT NOT NULL,
  quality         TEXT NOT NULL,
  state           TEXT NOT NULL,
  note            TEXT NOT NULL,
  done            INTEGER NOT NULL,
  total           INTEGER NOT NULL,
  release_quality TEXT NOT NULL,
  folder          TEXT NOT NULL,
  created         INTEGER NOT NULL,
  ended           INTEGER NOT NULL
);
