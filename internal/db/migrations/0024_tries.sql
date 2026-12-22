-- Catalogue: how often a folder was searched since it changed; in prepare
-- the time to the next search grows with it (W-01). Rows from before were
-- searched once.
ALTER TABLE matches ADD COLUMN tries INTEGER NOT NULL DEFAULT 1;
