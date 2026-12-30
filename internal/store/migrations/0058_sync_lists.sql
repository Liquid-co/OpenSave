-- The list of files that shouldn't sync is one per game for all the devices
-- that sync it. When it was last changed, on whichever device that was (Unix
-- milliseconds), says which of two lists is the one to go by. No row is a list
-- from before it was shared, or one nobody ever changed.
CREATE TABLE sync_lists (
    game_id    TEXT PRIMARY KEY REFERENCES games(id) ON DELETE CASCADE,
    changed_at INTEGER NOT NULL
);
