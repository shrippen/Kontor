-- Catalogue: the artist and the release group the first track of an album
-- names, '' if none; several artists count as none. Reading them from the
-- tags of every album made the page of the artists slow.
ALTER TABLE albums ADD COLUMN artist_id TEXT NOT NULL DEFAULT '';
ALTER TABLE albums ADD COLUMN group_id TEXT NOT NULL DEFAULT '';
UPDATE albums SET
    artist_id = CASE WHEN json_array_length(g.tags, '$.MUSICBRAINZ_ALBUMARTISTID') = 1
        THEN json_extract(g.tags, '$.MUSICBRAINZ_ALBUMARTISTID[0]') ELSE '' END,
    group_id = IFNULL(json_extract(g.tags, '$.MUSICBRAINZ_RELEASEGROUPID[0]'), '')
FROM track_tags g
WHERE g.track_id = (SELECT id FROM tracks WHERE folder = albums.folder ORDER BY disc, track LIMIT 1);
