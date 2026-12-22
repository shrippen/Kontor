-- Record: an index only, no data. What became of an inbox folder is looked
-- up also by the files a change put there; without it each folder reads
-- every step.
CREATE INDEX steps_to ON steps (to_root, to_rel);
