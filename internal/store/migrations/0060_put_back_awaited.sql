-- A save put back whose last files are still to come from the other devices
-- (deletion_holds, state 'fetching') is given to each of them once it has been
-- synced with, which a note for each keeps (internal/store/put_back.go,
-- AwaitPutBack). One from before there were notes gets them here: without, it
-- reads as synced with everybody, and the files it lacks as deleted.
INSERT OR IGNORE INTO peer_notes (game_id, peer_id, kind, value)
SELECT h.game_id, p.id, 'put_back:' || l.key, '0 '
FROM deletion_holds h, json_each(h.held) l, peers p
WHERE h.state = 'fetching' AND (l.key = '' OR EXISTS (
    SELECT 1 FROM game_root_sync_state r WHERE r.game_id = h.game_id AND r.root = l.key AND r.peer_id = p.id));
