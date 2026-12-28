-- Record: what a change writes (contents) is needed only until it is over. An
-- undo takes the files to the trash and back, never from here. Pictures would
-- else stay for good, in every copy of the database too (#362).
CREATE TRIGGER changes_contents AFTER UPDATE OF state ON changes
WHEN new.state IN ('applied', 'failed', 'undone')
BEGIN
    DELETE FROM contents WHERE change_id = new.id;
END;
DELETE FROM contents WHERE change_id IN (SELECT id FROM changes WHERE state IN ('applied', 'failed', 'undone'));

-- Previews a newer one took the place of, as repos.supersede tells them. From
-- the steps of the old one to those of the same file: CROSS JOIN keeps the
-- order, + keeps from_root off the index, which would read the whole inbox.
DELETE FROM contents WHERE change_id IN (
    SELECT o.id FROM changes o
    CROSS JOIN steps os ON os.change_id = o.id
    CROSS JOIN steps ns ON ns.from_root = os.from_root AND ns.from_rel = os.from_rel AND ns.change_id > o.id
    CROSS JOIN changes n ON n.id = ns.change_id
    WHERE o.state = 'planned' AND o.kind = 'import' AND +os.from_root = 'inbox'
        AND n.kind = o.kind AND n.library = o.library AND n.origin = 'owner');
DELETE FROM contents WHERE change_id IN (
    SELECT id FROM (SELECT id, state, max(id) OVER (PARTITION BY library, folder) AS newest FROM changes WHERE kind = 'picture')
    WHERE state = 'planned' AND id < newest);
