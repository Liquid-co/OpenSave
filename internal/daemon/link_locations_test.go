package daemon

import (
	"context"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/store"
)

// Linking says that two entries are one game, so the extra save locations of
// the one merged are that game's from then on. They still belonged to the entry
// that was about to go, and were refused: nothing covered those folders any
// more, and only the log said so.
func TestLinkGames_KeepsTheSaveLocationsOfTheEntryMerged(t *testing.T) {
	for name, busy := range map[string]bool{
		"the game is idle":             false,
		"the game is busy for a while": true, // as after every snapshot and sync
	} {
		t.Run(name, func(t *testing.T) {
			d := newTestDaemon(t)
			for _, id := range []string{"game", "same-game"} {
				if err := d.Store.CreateGame(store.Game{ID: id, Name: id, SavePath: t.TempDir(), ActiveBranch: "main"}); err != nil {
					t.Fatal(err)
				}
			}
			own, theirs, config := t.TempDir(), t.TempDir(), t.TempDir()
			for _, r := range []struct{ game, name, path string }{
				{"game", "both", own}, {"same-game", "both", theirs}, {"same-game", "config", config},
			} {
				if err := d.Store.AddGameRoot(r.game, r.name, r.path); err != nil {
					t.Fatal(err)
				}
			}

			if busy {
				done, err := d.P2P.Sync.Reading(context.Background(), "game")
				if err != nil {
					t.Fatal(err)
				}
				time.AfterFunc(300*time.Millisecond, done)
			}
			if err := d.LinkGames("game", "same-game"); err != nil {
				t.Fatal(err)
			}

			roots, err := d.Store.GameRootPaths("game")
			if err != nil || len(roots) != 2 || roots["config"] != config || roots["both"] != own {
				t.Errorf("save locations after linking = %v (%v), want config at %s and both still at %s", roots, err, config, own)
			}
		})
	}
}
