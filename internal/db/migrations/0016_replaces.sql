-- Record: the library folder an import replaces, i.e. puts in the trash as
-- a whole before the new album comes in (E-10); '' for any other change.
-- A later change of that folder blocks the undo as one of the new folder.
ALTER TABLE changes ADD COLUMN replaces TEXT NOT NULL DEFAULT '';
