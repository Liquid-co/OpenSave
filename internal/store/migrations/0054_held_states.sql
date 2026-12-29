-- The states of its save this device has held, in the order it held them.
--
-- With two devices, what they last agreed on is where both start from. With
-- three it falls behind: two of them each take a save from the third, and
-- neither syncs with the other until one of them has played on. Both had then
-- moved off what they agreed on, and somebody was asked to choose between a
-- save and the one it carried on from.
--
--   held_states    one row each time the save became another one: hash is of
--                  its files as a sync compares them, root the save location.
--   agreed_states  what this device last agreed on with a peer, where in that
--                  order it was, and how many agreements the two have had: the
--                  two devices' records can differ, and the higher count is the
--                  later one. A row whose hash is not the agreed one any more
--                  (a version without this table wrote that) says nothing.
CREATE TABLE held_states (
    seq     INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id TEXT NOT NULL,
    root    TEXT NOT NULL,
    hash    TEXT NOT NULL
);
CREATE INDEX idx_held_states ON held_states (game_id, root, hash);

CREATE TABLE agreed_states (
    game_id TEXT NOT NULL,
    peer_id TEXT NOT NULL,
    root    TEXT NOT NULL,
    hash    TEXT NOT NULL,
    seq     INTEGER NOT NULL,
    count   INTEGER NOT NULL,
    PRIMARY KEY (game_id, peer_id, root)
);
