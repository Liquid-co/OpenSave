-- Existing mapped locations need a generation for immediate acknowledgements.
-- 1 predates snapshots, preserving their historical deletion-hold semantics.
-- Keep existing generations and removal tombstones unchanged.
INSERT INTO game_root_mapped (game_id, name, mapped_ms)
SELECT game_id, name, 1 FROM game_roots
WHERE TRIM(path) != ''
ON CONFLICT(game_id, name) DO NOTHING;
