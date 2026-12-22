package syncengine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/store"
)

// autoSyncEnv is an engine whose game syncs by itself since 100, and whose
// peer holds a save this device does not have yet. taken is what the engine
// said it followed.
func autoSyncEnv(t *testing.T) (env *engineEnv, taken *[]bool) {
	t.Helper()
	env = setupEngine(t)
	if _, err := env.store.TakeAutoSync("game1", store.AutoSync{On: true, At: 100}); err != nil {
		t.Fatal(err)
	}
	write(t, env.remoteDir, "slot1.sav", "played there")
	taken = &[]bool{}
	env.engine.OnAutoSyncTaken = func(gameID, peerID string, on bool) {
		if gameID != "game1" || peerID != env.peer.ID {
			t.Errorf("followed the switch of %q as on %q", gameID, peerID)
		}
		*taken = append(*taken, on)
	}
	return env, taken
}

func (env *engineEnv) syncs(t *testing.T) bool {
	t.Helper()
	g, err := env.store.GetGame("game1")
	if err != nil {
		t.Fatal(err)
	}
	return g.AutoSync
}

func (env *engineEnv) has(rel string) bool {
	_, err := os.Stat(filepath.Join(env.localDir, rel))
	return err == nil
}

func (env *engineEnv) settle(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); env.engine.SyncBusy("game1"); {
		if time.Now().After(end) {
			t.Fatal("still syncing")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The game was set not to sync by itself on the other device while this one
// was away. The first automatic sync learns of it, and moves nothing: not
// this time, not after.
func TestAutomaticSync_EndsWhereTheOtherDeviceHasItOff(t *testing.T) {
	env, taken := autoSyncEnv(t)
	env.transport.autoSync = &store.AutoSync{On: false, At: 200}
	auto := Automatic(context.Background())

	res, err := env.engine.SyncGame(auto, "game1", []Peer{env.peer})
	if err != nil {
		t.Fatal(err)
	}
	if got := res[env.peer.ID].Status; got != "auto_sync_off" {
		t.Errorf("status %q, want auto_sync_off", got)
	}
	if env.has("slot1.sav") {
		t.Error("the other device's save was fetched for a game set not to sync by itself")
	}
	if env.syncs(t) || len(*taken) != 1 || (*taken)[0] {
		t.Errorf("syncs by itself here still: %v; said it followed %v, want one turning-off", env.syncs(t), *taken)
	}
	if synced, _ := env.store.GameLastSynced("game1"); len(synced) != 0 {
		t.Errorf("a sync that ended before it compared anything counts as one: %v", synced)
	}

	asked := env.transport.manifestCalls
	if _, err := env.engine.SyncGame(auto, "game1", []Peer{env.peer}); !errors.Is(err, ErrAutoSyncOff) {
		t.Errorf("the next automatic sync: %v, want ErrAutoSyncOff", err)
	}
	if env.transport.manifestCalls != asked {
		t.Error("the other device was asked again for a game that does not sync by itself")
	}

	// "Sync now" still does.
	if _, err := env.engine.SyncGame(context.Background(), "game1", []Peer{env.peer}); err != nil {
		t.Fatal(err)
	}
	if !env.has("slot1.sav") {
		t.Error("a sync somebody asked for fetched nothing")
	}
	if len(*taken) != 1 {
		t.Errorf("said it followed %v, want nothing after the first", *taken)
	}
}

// The game is off there, and this device has two others: neither is synced
// with, as the switch is the same for all of them.
func TestAutomaticSync_EndsForTheOtherDevicesToo(t *testing.T) {
	env, _ := autoSyncEnv(t)
	env.transport.autoSync = &store.AutoSync{On: false, At: 200}
	other := Peer{ID: "node_other", Name: "Laptop", Address: "127.0.0.1", Port: 9998}
	if _, err := env.engine.SyncGame(Automatic(context.Background()), "game1", []Peer{env.peer, other}); err != nil {
		t.Fatal(err)
	}
	if env.transport.manifestCalls != 1 {
		t.Errorf("%d devices were asked, want only the first", env.transport.manifestCalls)
	}
}

// A sync somebody asked for runs to its end, and what it learns is kept.
func TestAskedSync_RunsWhateverTheSwitchSays(t *testing.T) {
	env, taken := autoSyncEnv(t)
	env.transport.autoSync = &store.AutoSync{On: false, At: 200}
	if _, err := env.engine.SyncGame(context.Background(), "game1", []Peer{env.peer}); err != nil {
		t.Fatal(err)
	}
	if !env.has("slot1.sav") {
		t.Error("a sync somebody asked for was ended by the switch")
	}
	if env.syncs(t) || len(*taken) != 1 {
		t.Errorf("syncs by itself here still: %v; followed %v", env.syncs(t), *taken)
	}
}

func TestSync_SaysAndFollowsTheSwitch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		here   store.AutoSync
		there  *store.AutoSync
		want   bool
		follow int
	}{
		{"on there later", store.AutoSync{On: false, At: 100}, &store.AutoSync{On: true, At: 200}, true, 1},
		{"on there earlier", store.AutoSync{On: false, At: 200}, &store.AutoSync{On: true, At: 100}, false, 0},
		{"the same there", store.AutoSync{On: false, At: 200}, &store.AutoSync{On: false, At: 200}, false, 0},
		{"a version that does not say", store.AutoSync{On: true, At: 200}, nil, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := setupEngine(t)
			follow := 0
			env.engine.OnAutoSyncTaken = func(string, string, bool) { follow++ }
			if _, err := env.store.TakeAutoSync("game1", tc.here); err != nil {
				t.Fatal(err)
			}
			env.transport.autoSync = tc.there
			if _, err := env.engine.SyncGame(context.Background(), "game1", []Peer{env.peer}); err != nil {
				t.Fatal(err)
			}
			if said := env.transport.asked[0].AutoSync; said == nil || *said != tc.here {
				t.Errorf("told the other device %+v, want %+v", said, tc.here)
			}
			if got := env.syncs(t); got != tc.want || follow != tc.follow {
				t.Errorf("syncs by itself: %v, want %v; followed %d times, want %d", got, tc.want, follow, tc.follow)
			}
		})
	}
}

// Something changed while a sync ran, so another was to follow it. The one
// running learns that the game is off: the one that follows moves nothing
// either, unless somebody asked for a sync meanwhile.
func TestQueuedSync_IsStillAutomatic(t *testing.T) {
	for _, tc := range []struct {
		name  string
		queue []context.Context
		want  bool
	}{
		{"nobody asked", []context.Context{Automatic(context.Background())}, false},
		{"somebody asked", []context.Context{context.Background()}, true},
		{"somebody asked, and then a change came", []context.Context{context.Background(), Automatic(context.Background())}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := autoSyncEnv(t)
			env.transport.autoSync = &store.AutoSync{On: false, At: 200}
			first := true
			env.transport.onFetchManifest = func() {
				if !first {
					return
				}
				first = false
				for _, ctx := range tc.queue {
					if _, err := env.engine.SyncGame(ctx, "game1", []Peer{env.peer}); !errors.Is(err, ErrSyncQueued) {
						t.Errorf("setup: a sync during a sync: %v, want it queued", err)
					}
				}
			}
			if _, err := env.engine.SyncGame(Automatic(context.Background()), "game1", []Peer{env.peer}); err != nil {
				t.Fatal(err)
			}
			env.settle(t)
			if got := env.has("slot1.sav"); got != tc.want {
				t.Errorf("the save was fetched: %v, want %v", got, tc.want)
			}
		})
	}
}

// The other device was busy with the game when asked, so it is asked again,
// and by then it says the game is off.
func TestAutomaticSync_AskedAgainIsStillAutomatic(t *testing.T) {
	env, _ := autoSyncEnv(t)
	env.transport.busyFor = 1
	env.transport.autoSync = &store.AutoSync{On: false, At: 200}
	if _, err := env.engine.SyncGame(Automatic(context.Background()), "game1", []Peer{env.peer}); err != nil {
		t.Fatal(err)
	}
	env.settle(t)
	if env.transport.manifestCalls != 2 {
		t.Fatalf("setup: the other device was asked %d times, want twice", env.transport.manifestCalls)
	}
	if env.has("slot1.sav") {
		t.Error("the save was fetched for a game set not to sync by itself")
	}
}

// While the game's folders are being changed a sync waits its turn, and is
// still the kind it was.
func TestTopologyMutation_KeepsWhatWasAsked(t *testing.T) {
	for _, asked := range []bool{false, true} {
		env, _ := autoSyncEnv(t)
		env.engine.OnlinePeers = func() []Peer { return []Peer{env.peer} }
		env.transport.autoSync = &store.AutoSync{On: false, At: 200}
		ctx := context.Background()
		if !asked {
			ctx = Automatic(ctx)
		}
		release, ok := env.engine.TryTopologyMutation("game1")
		if !ok {
			t.Fatal("setup: the game is busy")
		}
		if _, err := env.engine.SyncGame(ctx, "game1", []Peer{env.peer}); !errors.Is(err, ErrSyncQueued) {
			t.Fatalf("setup: %v, want it queued", err)
		}
		release()
		env.settle(t)
		if got := env.has("slot1.sav"); got != asked {
			t.Errorf("asked for: %v; the save was fetched: %v", asked, got)
		}
	}
}
