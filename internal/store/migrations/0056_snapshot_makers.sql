-- Which device made each snapshot a game's save carries on from.
--
-- A snapshot goes by the millisecond it was taken in, and two devices can each
-- take one in the same. A device that carried on from the one was then found
-- to carry on from the other as well, and the save of that one was replaced by
-- it, although nobody had chosen between the two.
--
--   makers  for the snapshots in cloud_heads.chain, by id, the device that
--           made it (store.MakerTag). One that is not in here was made before
--           this was recorded, or by a device that does not say.
CREATE TABLE cloud_head_makers (
    game_id TEXT PRIMARY KEY,
    makers  TEXT NOT NULL
);
