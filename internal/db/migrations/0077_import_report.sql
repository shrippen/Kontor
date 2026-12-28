-- Record: why a previewed or applied import took its release and where each
-- field comes from, as JSON (#291); '' for none. Lists of changes do not read it.
ALTER TABLE changes ADD COLUMN report TEXT NOT NULL DEFAULT '';
