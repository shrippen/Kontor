-- Record: why a previewed or applied import took its release and where each
-- field comes from, as JSON (#291). Its own table: in the row of the change, a
-- report would be read along by every query that looks through the changes.
CREATE TABLE reports (
    change_id INTEGER PRIMARY KEY REFERENCES changes(id) ON DELETE CASCADE,
    report    TEXT NOT NULL
);
