-- What closing the window does on a desktop with a tray: hide OpenSave there
-- and go on syncing (1, as always), or quit (0). Settings -> General.
--
-- Numbered past 0050 because the ui-overhaul branch already has migrations
-- 0048 to 0050; migrations are tracked by name, so the gap is harmless.
ALTER TABLE settings ADD COLUMN close_to_tray INTEGER NOT NULL DEFAULT 1;
