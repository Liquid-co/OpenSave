-- When a game came to the branch it is on.
--
-- Which branch a game is on is one choice for all its devices. With two, the
-- one that switched knew that the other was still to follow. With three, a
-- device that had just followed met one that had not, and followed that one
-- back: the switch went round and could be undone, and an empty new branch was
-- filled with the save of the old one.
--
--   branch  the branch this is about; of another one it says nothing (a
--           version without this table switched since)
--   at_ms   when somebody switched to it, by the clock of the device they did
--           that on, but later than every switch known there. The later one is
--           the one to follow.
CREATE TABLE branch_since (
    game_id TEXT PRIMARY KEY,
    branch  TEXT NOT NULL,
    at_ms   INTEGER NOT NULL
);
