-- The lists of files that shouldn't sync a game had before the one it has now.
--
-- What two devices last agreed on is a hash of the save without those files.
-- Once the list is another one, no save matches it any more. The save as it
-- was at that moment was then recorded as agreed on, although either device
-- could have been played on since they met: that one read as the side that had
-- not moved, and the other's older save replaced it.
--
-- With the lists from before, the agreement is read as it was written.
CREATE TABLE former_rules (
    seq     INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id TEXT NOT NULL,
    rules   TEXT NOT NULL
);
CREATE INDEX idx_former_rules ON former_rules (game_id);
