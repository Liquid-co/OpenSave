package e2e

import (
	"net/http"
	"testing"
	"time"

	"github.com/opensave/opensave/testutil"
)

// The contract the desktop UI depends on for the manual-snapshot budget.
//
// The Configuration tab reads maxManualSnapshots off the game payload and
// PATCHes it back with the rest of the form. Nothing in the Svelte build
// checks either field name — a rename on the Go side would leave the input
// silently bound to undefined, save 0 over whatever the user had, and look
// like it worked. This pins both directions.
func TestRetentionAPI_ManualBudgetRoundTripsThroughTheGamePayload(t *testing.T) {
	a := testutil.NewTestDaemon(t, "RetAPI")
	a.WriteSave("slot1.sav", "x")
	gameID := a.TrackGame("Retention API")

	type gamePayload struct {
		ID                 string `json:"id"`
		MaxSnapshots       int    `json:"maxSnapshots"`
		MaxManualSnapshots int    `json:"maxManualSnapshots"`
		AutoSync           bool   `json:"autoSync"`
	}

	// The field must be present and default to "keep forever".
	var initial gamePayload
	a.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{}, &initial)
	if initial.MaxManualSnapshots != 0 {
		t.Errorf("a new game reports maxManualSnapshots = %d, want 0 (keep forever)",
			initial.MaxManualSnapshots)
	}

	// The UI sends the whole form back, so send both limits together.
	var saved gamePayload
	a.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{
		"maxSnapshots":       5,
		"maxManualSnapshots": 9,
		"autoSync":           true,
	}, &saved)
	if saved.MaxManualSnapshots != 9 {
		t.Errorf("PATCH returned maxManualSnapshots = %d, want 9", saved.MaxManualSnapshots)
	}
	if saved.MaxSnapshots != 5 {
		t.Errorf("PATCH returned maxSnapshots = %d, want 5", saved.MaxSnapshots)
	}

	// And it must survive a re-read, not just be echoed back.
	var reread gamePayload
	a.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{}, &reread)
	if reread.MaxManualSnapshots != 9 {
		t.Errorf("after re-reading, maxManualSnapshots = %d, want 9 — the value was echoed but not stored",
			reread.MaxManualSnapshots)
	}

	// A PATCH that omits the field must not silently reset it. The UI always
	// sends it, but the Decky plugin and any external tooling do not.
	var partial gamePayload
	a.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{"autoSync": true}, &partial)
	if partial.MaxManualSnapshots != 9 {
		t.Errorf("a PATCH that omitted maxManualSnapshots reset it to %d",
			partial.MaxManualSnapshots)
	}
}

// The global default lives in Settings and is what newly tracked games
// inherit. Same reasoning: the Settings screen clones the whole payload, so
// the field has to survive a settings round trip.
func TestRetentionAPI_GlobalManualDefaultRoundTrips(t *testing.T) {
	a := testutil.NewTestDaemon(t, "RetAPIDefault")

	type settingsPayload struct {
		DefaultMaxSnapshots       int `json:"defaultMaxSnapshots"`
		DefaultMaxManualSnapshots int `json:"defaultMaxManualSnapshots"`
	}

	var before settingsPayload
	a.API(http.MethodGet, "/api/settings", nil, &before)
	if before.DefaultMaxManualSnapshots != 0 {
		t.Errorf("the default manual budget starts at %d, want 0 (keep forever)",
			before.DefaultMaxManualSnapshots)
	}

	var saved settingsPayload
	a.API(http.MethodPost, "/api/settings", map[string]any{
		"defaultMaxManualSnapshots": 6,
	}, &saved)
	if saved.DefaultMaxManualSnapshots != 6 {
		t.Errorf("saving the default returned %d, want 6", saved.DefaultMaxManualSnapshots)
	}

	var reread settingsPayload
	a.API(http.MethodGet, "/api/settings", nil, &reread)
	if reread.DefaultMaxManualSnapshots != 6 {
		t.Errorf("after re-reading, the default is %d, want 6", reread.DefaultMaxManualSnapshots)
	}

	// A game tracked after the change inherits it.
	a.WriteSave("slot1.sav", "y")
	gameID := a.TrackGame("Inheriting Game")
	if !testutil.WaitFor(15*time.Second, func() bool {
		var g struct {
			MaxManualSnapshots int `json:"maxManualSnapshots"`
		}
		a.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{}, &g)
		return g.MaxManualSnapshots == 6
	}) {
		var g struct {
			MaxManualSnapshots int `json:"maxManualSnapshots"`
		}
		a.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{}, &g)
		t.Errorf("a newly tracked game got maxManualSnapshots = %d, want the global default 6",
			g.MaxManualSnapshots)
	}
}

// Every way a game comes to be tracked goes by the numbers for new games: one
// that arrives from a paired device kept 5 whatever they said, one brought
// back by undoing a link 20, and "keep everything" was not taken as an answer.
func TestRetentionAPI_EveryNewGameKeepsWhatSettingsSay(t *testing.T) {
	type limits struct {
		MaxSnapshots       int `json:"maxSnapshots"`
		MaxManualSnapshots int `json:"maxManualSnapshots"`
	}
	of := func(d *testutil.TestDaemon, gameID string) (l limits) {
		d.API(http.MethodPatch, "/api/games/"+gameID, map[string]any{}, &l)
		return l
	}
	newGamesKeep := func(d *testutil.TestDaemon, auto, manual int) {
		d.API(http.MethodPost, "/api/settings", map[string]any{
			"defaultMaxSnapshots": auto, "defaultMaxManualSnapshots": manual,
		}, nil)
	}

	a, b := testutil.NewTestDaemon(t, "Limits-A"), testutil.NewTestDaemon(t, "Limits-B")
	a.PairWith(b)
	newGamesKeep(b, 8, 4)
	b.API(http.MethodPost, "/api/peers/"+a.NodeID()+"/choose-folders", map[string]any{"allowed": true}, nil)
	a.WriteSave("slot1.sav", "v1")
	gameID := a.TrackGame("Limits")
	syncTo(a, gameID, b.NodeID())
	if !testutil.WaitFor(30*time.Second, func() bool { _, err := b.Daemon.Store.GetGame(gameID); return err == nil }) {
		t.Fatal("setup: the game never arrived")
	}
	if got := of(b, gameID); got != (limits{8, 4}) {
		t.Errorf("a game from a paired device keeps %+v, want 8 and 4", got)
	}

	newGamesKeep(a, 0, 0)
	dir := t.TempDir()
	writeIn(t, dir, "slot1.sav", "other")
	var made struct {
		ID string `json:"id"`
		limits
	}
	a.API(http.MethodPost, "/api/games", map[string]string{"name": "All Kept", "savePath": dir}, &made)
	if made.limits != (limits{0, 0}) || of(a, made.ID) != (limits{0, 0}) {
		t.Errorf("a game tracked with everything kept keeps %+v, said to keep %+v", of(a, made.ID), made.limits)
	}

	// Linked into another and brought back.
	newGamesKeep(a, 9, 6)
	a.API(http.MethodPost, "/api/games/"+gameID+"/link", map[string]string{"alias": made.ID}, nil)
	if _, err := a.Daemon.Store.GetGame(made.ID); err == nil {
		t.Fatal("setup: the game was not linked")
	}
	a.API(http.MethodDelete, "/api/games/"+gameID+"/alias/"+made.ID, nil, nil)
	if got := of(a, made.ID); got != (limits{9, 6}) {
		t.Errorf("a game brought back keeps %+v, want 9 and 6", got)
	}
}
