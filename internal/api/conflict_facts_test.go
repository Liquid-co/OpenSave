package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/store"
)

// Only the part of a session after the last sync counts, and a device with
// no session since says so rather than claiming none was played.
func TestConflictSide_CountsOnlyAfterTheMark(t *testing.T) {
	mark := int64(10_000)
	side := sideOf([]store.PlaySession{
		{StartedMs: 2_000, EndedMs: 5_000},   // before: not counted
		{StartedMs: 8_000, EndedMs: 12_000},  // straddles: 2 s of it
		{StartedMs: 20_000, EndedMs: 50_000}, // after: all 30 s
	}, mark)
	if !side.Recorded || side.PlayedMs != 32_000 || side.LastPlayedMs != 50_000 {
		t.Fatalf("got recorded=%v played=%d last=%d, want true 32000 50000", side.Recorded, side.PlayedMs, side.LastPlayedMs)
	}
	if len(side.Sessions) != 2 || side.Sessions[0] != [2]int64{10_000, 12_000} {
		t.Fatalf("sessions drawn = %v, want the straddling one cut at the mark", side.Sessions)
	}
	if none := sideOf(nil, mark); none.Recorded || none.PlayedMs != 0 {
		t.Fatalf("no sessions read as recorded: %+v", none)
	}
}

func TestConflictFacts_FromTheRecords(t *testing.T) {
	ts := startTestServer(t)
	st := ts.daemon.Store
	_, raw := ts.do(t, http.MethodPost, "/api/games", map[string]string{"name": "Cuphead", "savePath": ts.saveDir})
	var gameID string
	_ = json.Unmarshal(raw["id"], &gameID)
	// Paired, but nothing answers at its address: the dialog must still open,
	// from what is kept.
	if err := st.UpsertPeer(store.Peer{ID: "deck-1", Name: "Steam Deck", Address: "127.0.0.1", Port: 1, Status: "online"}); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	synced := now.Add(-3 * time.Hour)
	if err := st.UpdateGamePeerLastSynced(gameID, "deck-1", synced.UTC().Format("2006-01-02T15:04:05.000Z")); err != nil {
		t.Fatal(err)
	}
	ms := func(d time.Duration) int64 { return synced.Add(d).UnixMilli() }
	// Here: one session before the sync, one of 75 minutes after it.
	_ = st.AddPlaySession(gameID, ms(-2*time.Hour), ms(-time.Hour))
	_ = st.AddPlaySession(gameID, ms(30*time.Minute), ms(105*time.Minute))
	// The Deck told of 25 minutes after it, and of another game.
	if _, err := st.AddPeerPlaySessions("deck-1", []store.PlaySession{
		{GameID: gameID, StartedMs: ms(2 * time.Hour), EndedMs: ms(145 * time.Minute)},
		{GameID: "other", StartedMs: ms(time.Hour), EndedMs: ms(3 * time.Hour)},
	}, now); err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	resp, err := http.Get(ts.base + "/api/games/" + gameID + "/conflict-facts?peer=deck-1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if took := time.Since(started); took > peerPlayWait+2*time.Second {
		t.Errorf("an unreachable device held the dialog for %v", took)
	}
	var f conflictFacts
	if err := json.NewDecoder(resp.Body).Decode(&f); err != nil {
		t.Fatal(err)
	}
	if want := synced.UnixMilli(); f.LastSyncedMs != want {
		t.Errorf("lastSyncedMs = %d, want %d", f.LastSyncedMs, want)
	}
	if f.Here.PlayedMs != (75 * time.Minute).Milliseconds() {
		t.Errorf("here played %v, want 75m", time.Duration(f.Here.PlayedMs)*time.Millisecond)
	}
	if f.Peer.PlayedMs != (25*time.Minute).Milliseconds() || f.Peer.LastPlayedMs != ms(145*time.Minute) {
		t.Errorf("the Deck: played %v, last %d", time.Duration(f.Peer.PlayedMs)*time.Millisecond, f.Peer.LastPlayedMs)
	}
	if f.ClockKnown {
		t.Error("the clock of a device that never answered was reported as known")
	}

	// A device never synced with: everything it told of counts, and the mark is 0.
	if err := st.UpsertPeer(store.Peer{ID: "lap-1", Name: "Laptop", Address: "127.0.0.1", Port: 1, Status: "offline"}); err != nil {
		t.Fatal(err)
	}
	resp2, err := http.Get(ts.base + "/api/games/" + gameID + "/conflict-facts?peer=lap-1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var g conflictFacts
	_ = json.NewDecoder(resp2.Body).Decode(&g)
	if g.LastSyncedMs != 0 || g.Peer.Recorded {
		t.Errorf("never-synced laptop: mark %d, recorded %v; want 0 and Not recorded", g.LastSyncedMs, g.Peer.Recorded)
	}

	if r, _ := http.Get(ts.base + "/api/games/" + gameID + "/conflict-facts?peer=nobody"); r.StatusCode != http.StatusNotFound {
		t.Errorf("an unpaired device answered %d, want 404", r.StatusCode)
	}
}

// The dialog says why it asks: the game was given another folder here, which
// holds another save. Tracked again in the folder it had, it was not.
func TestConflictFacts_SayTheFolderIsNew(t *testing.T) {
	ts := startTestServer(t)
	st := ts.daemon.Store
	if err := st.UpsertPeer(store.Peer{ID: "deck-1", Name: "Steam Deck", Address: "127.0.0.1", Port: 1, Status: "offline"}); err != nil {
		t.Fatal(err)
	}
	var gameID string
	track := func() {
		t.Helper()
		_, raw := ts.do(t, http.MethodPost, "/api/games", map[string]string{"name": "Cuphead", "savePath": ts.saveDir})
		_ = json.Unmarshal(raw["id"], &gameID)
	}
	facts := func() (f conflictFacts) {
		t.Helper()
		resp, err := http.Get(ts.base + "/api/games/" + gameID + "/conflict-facts?peer=deck-1")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(&f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	track()
	if facts().NewFolder {
		t.Error("a game tracked for the first time reads as given another folder")
	}
	if resp, _ := ts.do(t, http.MethodDelete, "/api/games/"+gameID, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("untrack answered %d", resp.StatusCode)
	}
	track()
	if facts().NewFolder {
		t.Error("a game tracked again in its folder reads as given another")
	}
	if err := st.UpdateGamePeerLastSynced(gameID, "deck-1", "2026-01-01T00:00:00.000Z"); err != nil {
		t.Fatal(err)
	}
	played := time.Now().Add(-time.Hour)
	_ = st.AddPlaySession(gameID, played.UnixMilli(), played.Add(30*time.Minute).UnixMilli())
	if resp, body := ts.do(t, http.MethodPatch, "/api/games/"+gameID, map[string]string{"savePath": t.TempDir()}); resp.StatusCode != http.StatusOK {
		t.Fatalf("changing the folder answered %d: %v", resp.StatusCode, body)
	}
	if f := facts(); !f.NewFolder || f.LastSyncedMs != 0 {
		t.Errorf("given another folder: new %v, last synced %d, want new and never", f.NewFolder, f.LastSyncedMs)
	} else if f.Here.Recorded {
		t.Errorf("%v played on the old folder's save counts for the new one's", time.Duration(f.Here.PlayedMs)*time.Millisecond)
	}
}
