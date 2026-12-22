-- Record: an index only, no data. What became of an inbox folder is looked
-- up by the files its changes took; without it each folder reads every step.
CREATE INDEX steps_from ON steps (from_root, from_rel);
