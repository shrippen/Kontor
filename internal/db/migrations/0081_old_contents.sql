-- Record: what a change writes (contents) is needed only until it is over. An
-- undo takes the files to the trash and back, never from here. Pictures would
-- else stay for good, in every copy of the database too (#362).
CREATE TRIGGER changes_contents AFTER UPDATE OF state ON changes
WHEN new.state IN ('applied', 'failed', 'undone')
BEGIN
    DELETE FROM contents WHERE change_id = new.id;
END;
DELETE FROM contents WHERE change_id IN (SELECT id FROM changes WHERE state IN ('applied', 'failed', 'undone'));

-- Previews a newer one took the place of, as repos.supersede tells them.
DELETE FROM contents WHERE change_id IN (
    SELECT o.id FROM changes o JOIN changes n ON n.id > o.id AND n.library = o.library AND n.kind = o.kind AND n.origin = 'owner'
    WHERE o.state = 'planned' AND (o.kind = 'picture' AND n.folder = o.folder
        OR o.kind = 'import' AND EXISTS (SELECT 1 FROM steps ns JOIN steps os ON os.from_root = ns.from_root AND os.from_rel = ns.from_rel
            WHERE ns.change_id = n.id AND ns.from_root = 'inbox' AND os.change_id = o.id)));
