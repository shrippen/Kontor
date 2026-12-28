-- Record: finds the other changes of an album without reading the whole
-- history. Which came later their end tells, not their number (#363).
CREATE INDEX changes_folder ON changes(folder);
CREATE INDEX changes_replaces ON changes(replaces) WHERE replaces <> '';
