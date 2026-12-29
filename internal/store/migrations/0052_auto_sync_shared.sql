-- "Sync automatically" is one switch per game for all the devices that sync it:
-- turned off on one, it is off on the others too. When it was last chosen, on
-- whichever device that was (Unix milliseconds), says which of two devices that
-- have it differently is to follow the other. 0 is a game from before the switch
-- was shared, or one nobody ever changed it for.
ALTER TABLE games ADD COLUMN auto_sync_at INTEGER NOT NULL DEFAULT 0;
