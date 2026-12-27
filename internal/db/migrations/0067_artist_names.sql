-- Catalogue: searches stored before a hit kept every name of its artist (Z-05)
-- are searched again, else auto could import an album the library has under
-- another name. Only those a pass could import from: a row with a problem (e.g.
-- files the owner left out) or with a preview of the owner's stays.
DELETE FROM matches WHERE problem = ''
    AND CAST(candidates AS TEXT) NOT IN ('', 'null', '[]')
    AND NOT EXISTS (SELECT 1 FROM changes JOIN steps ON steps.change_id = changes.id
        WHERE changes.kind = 'import' AND changes.state = 'planned' AND changes.origin = 'owner'
            AND steps.from_root = 'inbox'
            AND substr(steps.from_rel, 1, length(matches.folder) + 1) = matches.folder || '/');
