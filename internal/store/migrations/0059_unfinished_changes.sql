-- What OpenSave is replacing a game's save with, from the first file it touches
-- to the last. Still here when OpenSave starts, it was closed in between, and
-- the save is part one version and part the other: it is put back from the copy
-- kept before (safety_id; '' when there was no save).
--
--   target_id  the snapshot being put in place; '' for a sync
--   branch     the branch the game was on before
--   incoming   JSON: save location -> path -> what the file is to hold
CREATE TABLE unfinished_changes (
    game_id    TEXT PRIMARY KEY REFERENCES games(id) ON DELETE CASCADE,
    started_at INTEGER NOT NULL,
    safety_id  TEXT NOT NULL,
    target_id  TEXT NOT NULL,
    branch     TEXT NOT NULL,
    incoming   TEXT NOT NULL
);
