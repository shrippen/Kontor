-- Record: a mark keeps the size and time of its file, so that the file is
-- told again after a rename outside Kontor (Y-04).
ALTER TABLE track_notes ADD COLUMN size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE track_notes ADD COLUMN changed INTEGER NOT NULL DEFAULT 0; -- ns since 1970, as in files
UPDATE track_notes SET size = f.size, changed = f.changed FROM files f
    WHERE f.folder = track_notes.folder AND f.name = track_notes.name;
CREATE INDEX track_notes_stamp ON track_notes(size, changed);

-- A mark takes the stamp when it is set, and again when its file is read anew.
CREATE TRIGGER track_notes_stamped AFTER INSERT ON track_notes BEGIN
    UPDATE track_notes SET size = f.size, changed = f.changed FROM files f
        WHERE track_notes.folder = NEW.folder AND track_notes.name = NEW.name
            AND f.folder = NEW.folder AND f.name = NEW.name;
END;
CREATE TRIGGER files_stamp_marks AFTER INSERT ON files BEGIN
    UPDATE track_notes SET size = NEW.size, changed = NEW.changed WHERE folder = NEW.folder AND name = NEW.name;
END;
