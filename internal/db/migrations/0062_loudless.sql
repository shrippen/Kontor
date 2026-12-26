-- Catalogue: the albums with a track that lacks loudness tags it could take
-- (Z-04), written with the album. Those read before are judged here from
-- their tags; WMA, APE, WV and MPC cannot take any.
CREATE TABLE loudless (
    folder TEXT PRIMARY KEY REFERENCES albums(folder) ON DELETE CASCADE
) WITHOUT ROWID;

INSERT INTO loudless (folder)
SELECT DISTINCT t.folder FROM tracks t JOIN track_tags g ON g.track_id = t.id
WHERE t.problem = ''
  AND lower(t.name) NOT LIKE '%.wma' AND lower(t.name) NOT LIKE '%.ape'
  AND lower(t.name) NOT LIKE '%.wv' AND lower(t.name) NOT LIKE '%.mpc'
  AND CASE WHEN t.codec = 'opus'
      THEN g.tags NOT LIKE '%"R128_TRACK_GAIN":["%' OR g.tags NOT LIKE '%"R128_ALBUM_GAIN":["%'
      ELSE g.tags NOT LIKE '%"REPLAYGAIN_TRACK_GAIN":["%' OR g.tags NOT LIKE '%"REPLAYGAIN_TRACK_PEAK":["%'
        OR g.tags NOT LIKE '%"REPLAYGAIN_ALBUM_GAIN":["%' OR g.tags NOT LIKE '%"REPLAYGAIN_ALBUM_PEAK":["%'
      END;
