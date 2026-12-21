-- Record: who asked for a change. 'owner' (the owner's preview, the command
-- line, an undo) or 'auto' (the automatic import's own try). Only a preview
-- of the owner holds auto back. Earlier changes count as the owner's.
ALTER TABLE changes ADD COLUMN origin TEXT NOT NULL DEFAULT 'owner';
