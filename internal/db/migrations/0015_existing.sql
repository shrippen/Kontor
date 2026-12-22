-- Catalogue: finding the album a release is in already (E-10) looks up
-- albums by release; a stored search keeps the sound of its folder and
-- the library folder its import ran into.
CREATE INDEX albums_release ON albums (release_id);
ALTER TABLE matches ADD COLUMN sound TEXT NOT NULL DEFAULT '';
ALTER TABLE matches ADD COLUMN existing TEXT NOT NULL DEFAULT '';
-- Searches made before keep their rows, so open previews stay valid; they
-- get a sound when their folder is searched again.
