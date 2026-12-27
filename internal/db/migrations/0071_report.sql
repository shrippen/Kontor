-- The report over Apprise (#267) tells what came in or failed since the last one.

-- Record: when a change was applied or failed, in seconds; 0: before this was
-- kept, or it has not ended.
ALTER TABLE changes ADD COLUMN ended INTEGER NOT NULL DEFAULT 0;
CREATE INDEX changes_ended ON changes(ended) WHERE ended > 0;

CREATE TRIGGER changes_end AFTER UPDATE OF state ON changes
WHEN new.state IN ('applied', 'failed') AND old.state <> new.state
BEGIN
    UPDATE changes SET ended = unixepoch() WHERE id = new.id;
END;
