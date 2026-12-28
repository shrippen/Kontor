-- Record: which change was carried out after which (#363). The number is given
-- with the preview, which may wait, and a clock may be set back: turn only
-- grows. 0: not carried out.
ALTER TABLE changes ADD COLUMN turn INTEGER NOT NULL DEFAULT 0;
CREATE INDEX changes_turn ON changes(turn);

-- What has no end mostly came before that was kept (0071). After a restored
-- copy, or a clock set back, the old order is a guess.
UPDATE changes SET turn = t.turn
    FROM (SELECT id, row_number() OVER (ORDER BY ended > 0, ended, id) AS turn FROM changes WHERE state = 'applied') t
    WHERE changes.id = t.id;

CREATE TRIGGER changes_turn_up AFTER UPDATE OF state ON changes
WHEN new.state = 'applied' AND old.state <> new.state
BEGIN
    UPDATE changes SET turn = 1 + (SELECT max(turn) FROM changes) WHERE id = new.id;
END;
CREATE TRIGGER changes_turn_new AFTER INSERT ON changes
WHEN new.state = 'applied'
BEGIN
    UPDATE changes SET turn = 1 + (SELECT max(turn) FROM changes) WHERE id = new.id;
END;

-- Finds the other changes of an album without reading the whole history.
CREATE INDEX changes_folder ON changes(folder);
CREATE INDEX changes_replaces ON changes(replaces) WHERE replaces <> '';
