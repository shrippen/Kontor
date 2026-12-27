-- Catalogue: searches stored before a hit kept every name of its artist (Z-05)
-- are searched again, else auto could import an album the library has under
-- another name. Only those a pass could import from: a row with a problem (e.g.
-- files the owner left out) or with a preview of the owner's stays. A preview
-- counts until something else happened to its folder (Changes.Planned).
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
