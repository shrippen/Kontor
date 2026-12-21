-- Record: who asked for a change. 'owner' (the owner's preview, the command
-- line, an undo) or 'auto' (the automatic import's own try). Only a preview
-- of the owner holds auto back. Before this, no planned change held anything
-- back, so one still planned counts as auto's; the rest as the owner's.
ALTER TABLE changes ADD COLUMN origin TEXT NOT NULL DEFAULT 'owner';
UPDATE changes SET origin = 'auto' WHERE state = 'planned';
