-- Record: the run that made a change, by its number in the library, so that all
-- changes of one run can be taken back at once (G-07). 0 is none: so it is for
-- every change made before.
ALTER TABLE changes ADD COLUMN run INTEGER NOT NULL DEFAULT 0;
