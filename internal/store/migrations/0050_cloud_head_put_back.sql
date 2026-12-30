-- Whether the save a game is at was put back from its history by somebody.
--
-- cloud_heads says which snapshot this device's save is and which saves it
-- carries on from. Paired devices now read each other's when they sync
-- directly, where a device found at a save the other has carried on from is
-- simply behind. One that was put back there on purpose is not behind, and is
-- asked about as before. Cleared by the next snapshot of the save.
ALTER TABLE cloud_heads ADD COLUMN put_back INTEGER NOT NULL DEFAULT 0;

-- A save put back before there was a column for it: it became this device's
-- save later than it was taken, which is in its id (snap_<unix ms>). So did one
-- taken from the cloud, which cannot be told apart here. Counted as put back
-- it is asked about once more than it needs to be, until it is played on.
UPDATE cloud_heads SET put_back = 1
 WHERE snapshot LIKE 'snap_%'
   AND CAST(strftime('%s', since) AS INTEGER) - CAST(substr(snapshot, 6) AS INTEGER) / 1000 > 2;
