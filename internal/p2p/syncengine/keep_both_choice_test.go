package syncengine

import (
	"context"
	"testing"

	"github.com/opensave/opensave/internal/store"
)

// "Keep both" goes on with this device's save, as "Keep mine" does, so this
// device's own next sync, before the peer has decided, must not take the
// peer's version either (choices.go).
func TestKeepBoth_SurvivesASyncBeforeThePeerDecides(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "save.dat", "local version")
	write(t, env.remoteDir, "save.dat", "remote version")
	if err := env.store.UpdatePeerLastSynced(env.peer.ID, "2026-01-01T00:00:00.000Z"); err != nil {
		t.Fatal(err)
	}
	if res, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil || res.Status != "conflict" {
		t.Fatalf("setup: expected a conflict, got %+v %v", res, err)
	}
	if _, err := env.engine.ResolveConflict(context.Background(), "game1", env.peer.ID, "merge-branch"); err != nil {
		t.Fatal(err)
	}
	if env.store.PeerNote("game1", env.peer.ID, store.NoteDeclined) == "" {
		t.Error("nothing noted about the version not carried on with")
	}
	res, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer)
	if err != nil {
		t.Fatal(err)
	}
	if got := readSave(t, env.localDir, "save.dat"); got != "local version" {
		t.Fatalf("\"Keep both\" undone by the next sync: save.dat is %q (status %q)", got, res.Status)
	}
}
