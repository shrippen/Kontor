-- Catalogue: searches stored before equal editions were told apart (prefer_release)
-- are searched again, else auto could import the one MusicBrainz named first. The
-- same rows as in 0067: one with a problem or a preview of the owner stays.
DELETE FROM matches WHERE problem = ''
    AND CAST(candidates AS TEXT) NOT IN ('', 'null', '[]')
    AND NOT EXISTS (SELECT 1 FROM changes JOIN steps ON steps.change_id = changes.id
        WHERE changes.kind = 'import' AND changes.state = 'planned' AND changes.origin = 'owner'
            AND steps.from_root = 'inbox'
            AND steps.from_rel > matches.folder || '/' AND steps.from_rel < matches.folder || '0'
            AND NOT EXISTS (SELECT 1 FROM changes later JOIN steps moved ON moved.change_id = later.id
                WHERE later.id > changes.id AND later.state <> 'planned'
                    AND (later.kind = 'import' OR later.state NOT IN ('undone', 'failed'))
                    AND (moved.from_root = 'inbox' AND moved.from_rel > matches.folder || '/' AND moved.from_rel < matches.folder || '0'
                        OR moved.to_root = 'inbox' AND moved.to_rel > matches.folder || '/' AND moved.to_rel < matches.folder || '0')));
