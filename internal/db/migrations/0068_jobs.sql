-- Record: the jobs the owner asked for that are not over, so that a restart
-- keeps them.
CREATE TABLE jobs (
    queue TEXT NOT NULL,
    seq   INTEGER NOT NULL, -- the order in the queue
    kind  TEXT NOT NULL,
    key   TEXT NOT NULL,
    data  TEXT NOT NULL,    -- what else the job needs, as JSON
    tries INTEGER NOT NULL DEFAULT 0, -- how often it began
    PRIMARY KEY (queue, seq)
) WITHOUT ROWID;
