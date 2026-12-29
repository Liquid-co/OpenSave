-- Which snapshots this device took, and which copies in the cloud are its own.
--
-- Devices that back up to the same place share one folder, and a copy's name
-- says the game, the branch and the moment, not whose it is. The clean-up after
-- an upload took every copy it had no snapshot of for one of its own, long
-- pruned here, and deleted it once enough newer ones were there: other devices'
-- snapshots, the ones somebody took by hand among them, and, on a new PC given
-- the old one's folder, the old one's.
--
--   made_by  the paired device that took the snapshot, when a sync kept it
--            here; empty for one taken here.
--
-- The snapshots already here say so in their comments, by the device's name.
ALTER TABLE snapshots ADD COLUMN made_by TEXT NOT NULL DEFAULT '';
UPDATE snapshots SET made_by = COALESCE((
    SELECT p.id FROM peers p
     WHERE snapshots.comment = 'Synced from peer: ' || p.name
        OR substr(snapshots.comment, 1, length('Synced from peer: ' || p.name || ' (')) = 'Synced from peer: ' || p.name || ' ('
     LIMIT 1), '')
 WHERE comment LIKE 'Synced from peer: %';

-- The copies this device put in the cloud. The clean-up deletes only these.
--
--   kind     what the snapshot was: auto, safety or manual. Once it is pruned
--            here there is nothing left to ask.
--   made_by  as above, in the form a cloud head's name has it.
--
-- No reference to games: a game untracked and tracked again goes on looking
-- after the copies it sent before.
CREATE TABLE cloud_sent (
    remote_name TEXT PRIMARY KEY,
    game_id     TEXT NOT NULL,
    kind        TEXT NOT NULL,
    made_by     TEXT NOT NULL DEFAULT ''
);

-- Every snapshot taken here before this has gone up if anything here has. Not
-- the ones a sync kept or that came from a backup file or from the cloud.
INSERT INTO cloud_sent (remote_name, game_id, kind)
SELECT game_id || '__' || branch_name || '__' || id || '.zip', game_id,
       CASE WHEN safety = 1 THEN 'safety' WHEN is_system_auto = 1 THEN 'auto' ELSE 'manual' END
  FROM snapshots
 WHERE comment NOT LIKE 'Synced from peer: %' AND comment <> 'Imported from backup';

-- How many automatic snapshots of each game, per branch, this device keeps in
-- the cloud: 0 is as many as it keeps here (the game's own limit), -1 is all of
-- them. The ones somebody takes are not counted.
ALTER TABLE settings ADD COLUMN cloud_keep INTEGER NOT NULL DEFAULT 0;
