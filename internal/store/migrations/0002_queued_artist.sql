-- Artist names of queued tracks, so refills can keep artists apart before
-- the tracks have played.
ALTER TABLE queued ADD COLUMN artist TEXT NOT NULL DEFAULT '';
