-- Record: the content a write step puts into its new file (lyrics, a
-- cover). Its own table: in the row of the step, a picture would be read
-- along by every query that looks through the steps.
CREATE TABLE contents (
    change_id INTEGER NOT NULL,
    seq       INTEGER NOT NULL,
    data      BLOB NOT NULL,
    PRIMARY KEY (change_id, seq),
    FOREIGN KEY (change_id, seq) REFERENCES steps(change_id, seq) ON DELETE CASCADE
);
INSERT INTO contents (change_id, seq, data)
    SELECT change_id, seq, CAST(content AS BLOB) FROM steps WHERE length(CAST(content AS BLOB)) > 0;
ALTER TABLE steps DROP COLUMN content;
