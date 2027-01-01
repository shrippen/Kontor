-- Catalogue: the check reads finer now: what lacks only the last moment, and
-- FLAC with bytes or samples to spare, are no damage. Their size and time stay,
-- so nobody would check them again. Their rows go; the hints about them are
-- gone until the next quiet hours, which find what is damaged anew.
DELETE FROM checked WHERE damage IN ('cut', 'holed');
