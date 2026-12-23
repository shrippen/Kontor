-- Catalogue: whether a search could not ask about the sound of a folder
-- (E-16). No search before this one did.
ALTER TABLE matches ADD COLUMN unheard INTEGER NOT NULL DEFAULT 1;
