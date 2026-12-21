-- Record: the content a write step puts into its new file (lyrics, say).
-- Empty for the other steps.
ALTER TABLE steps ADD COLUMN content TEXT NOT NULL DEFAULT '';
