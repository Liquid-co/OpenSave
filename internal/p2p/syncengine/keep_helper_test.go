package syncengine

import (
	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// keepingNothing is a snapshot manager whose restores and branch switches
// leave no file alone, as every one did before snapshot.Keep. These tests are
// about syncing; the daemon gives its manager this device's rules.
func keepingNothing(s *store.Store) *snapshot.Manager {
	m := snapshot.New(s)
	m.KeepFor = func(store.Game) snapshot.Keep { return snapshot.KeepNothing }
	return m
}
