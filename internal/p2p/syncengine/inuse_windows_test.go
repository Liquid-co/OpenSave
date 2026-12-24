package syncengine

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Another program has one of the files open that a sync is to replace or to
// delete, as a virus scanner, a backup or the game does.
func TestPull_AFileIsOpenInAnotherProgram(t *testing.T) {
	for _, name := range []string{"a.sav", "gone.sav"} {
		t.Run(name, func(t *testing.T) {
			env, was := aPull(t)
			open, err := os.Open(filepath.Join(env.localDir, name))
			if err != nil {
				t.Fatal(err)
			}
			defer open.Close()
			_, err = env.engine.SyncWithPeer(t.Context(), "game1", env.peer)
			if err == nil || !strings.Contains(err.Error(), name+" is open in another program") {
				t.Errorf("got %v, want it to say that %s is open", err, name)
			}
			if now := filesIn(t, env.localDir); !maps.Equal(now, was) {
				t.Errorf("the save is %v, it was %v", now, was)
			}

			// Closed while the next one waits for it.
			go func() {
				time.Sleep(300 * time.Millisecond)
				open.Close()
			}()
			if _, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil {
				t.Fatal(err)
			}
			if now, want := filesIn(t, env.localDir), filesIn(t, env.remoteDir); !maps.Equal(now, want) {
				t.Errorf("after the next sync the save is %v, want %v", now, want)
			}
			if env.transport.pullTriggers > 0 || len(env.transport.deletedOnPeer) > 0 {
				t.Errorf("the peer was asked for something: %d, %v", env.transport.pullTriggers, env.transport.deletedOnPeer)
			}
		})
	}
}
