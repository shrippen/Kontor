-- Record: an import that adds the lacking tracks of an album to its folder
-- keeps the audio files the folder held at the preview, as a JSON list
-- (E-10); '' for any other change. Its undo keeps it too.
ALTER TABLE changes ADD COLUMN joins TEXT NOT NULL DEFAULT '';
