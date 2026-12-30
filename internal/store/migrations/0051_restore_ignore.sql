-- A per-device list that adjusts, for restores only, which files a restore
-- leaves alone: read after the sync rules, so a line adds a file and a "!"
-- line takes one away (daemon.RestoreIgnoreText). Empty: restores leave alone
-- exactly what does not sync.
ALTER TABLE games ADD COLUMN restore_ignore TEXT NOT NULL DEFAULT '';
