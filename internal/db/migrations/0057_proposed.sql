-- Record: which changes write what MusicBrainz proposes, so that a field
-- protected after their preview is not written (T-03). '' is what the owner
-- wished himself; else the JSON list of the fields protected at the preview.
ALTER TABLE changes ADD COLUMN spared TEXT NOT NULL DEFAULT '';
