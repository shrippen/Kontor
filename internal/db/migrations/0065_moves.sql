-- Record: the move of albums the owner started (S-03), one row per album, so
-- that a restart keeps what is still to do.
CREATE TABLE moves (
    run    INTEGER NOT NULL, -- as in changes.run
    seq    INTEGER NOT NULL,
    folder TEXT NOT NULL,
    title  TEXT NOT NULL,
    stamp  TEXT NOT NULL,    -- what the preview showed
    state  TEXT NOT NULL,    -- "waiting", "done" or "skipped"
    why    TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (run, seq)
) WITHOUT ROWID;

-- A move asks per album whether its run has moved it already.
CREATE INDEX changes_run ON changes(run, replaces);
