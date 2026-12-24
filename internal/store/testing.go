package store

// ForgetPeerKeyForTest removes a peer's pinned public key and its
// authentication latch, putting the pairing in the state a version before
// key exchange left it in.
//
// Test-only, and exported for tests in other packages. There is deliberately
// no production path to this: SetPeerPublicKey refuses an empty key and
// UpsertPeer preserves the existing one, because a pinned key must survive
// every presence refresh and the only legitimate way to lose one is to
// unpair. A test modelling an old pairing needs to write the row directly.
func (s *Store) ForgetPeerKeyForTest(peerID string) error {
	_, err := s.db.Exec(`UPDATE peers SET public_key = '', auth_verified_ms = 0 WHERE id = ?`, peerID)
	return err
}

// SetSyncIgnoreForTest puts a list of files that shouldn't sync in place
// without the rest of what a change of it comes with (sync_list.go), as if the
// game had always had it. at is SyncList.At.
//
// Test-only. A list that changes with nothing recorded of the one before is
// what let an older save win.
func (s *Store) SetSyncIgnoreForTest(gameID, list string, at int64) error {
	if _, err := s.db.Exec(`UPDATE games SET sync_ignore = ? WHERE id = ?`, list, gameID); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT OR REPLACE INTO sync_lists (game_id, changed_at) VALUES (?, ?)`, gameID, at)
	return err
}

// PutBackAgreementForTest puts back what this device last agreed on with a
// peer about a game's save folder, as AgreementWith returned it: the report of
// what they agreed on since was lost.
//
// Test-only. SetAgreedHash would record a new agreement on the old state,
// later than the one the peer knows of.
func (s *Store) PutBackAgreementForTest(gameID, peerID string, a Agreement) error {
	if _, err := s.db.Exec(`UPDATE game_peer_sync_state SET agreed_hash = ? WHERE game_id = ? AND peer_id = ?`,
		a.Hash, gameID, peerID); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE agreed_states SET hash = ?, count = ?, seq = ? WHERE game_id = ? AND peer_id = ? AND root = ''`,
		a.Hash, a.Count, a.seq, gameID, peerID)
	return err
}
