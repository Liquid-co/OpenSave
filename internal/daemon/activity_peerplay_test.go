package daemon

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/internal/store"
)

// A save made on the Steam Deck and passed on by the laptop a moment later was
// not played on the laptop.
func TestActivity_LastPlayedWhereTheSaveWasMade(t *testing.T) {
	made := time.Now().Add(-time.Hour)
	for name, c := range map[string]struct {
		arrived time.Duration
		want    string
	}{
		"passed on at once":        {3 * time.Second, "Steam Deck"},
		"another save, much later": {30 * time.Minute, "Laptop"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newTestDaemon(t)
			if err := d.Store.CreateGame(store.Game{ID: "elden", Name: "Elden Ring", SavePath: filepath.Join(t.TempDir(), "elden"), ActiveBranch: "main"}); err != nil {
				t.Fatal(err)
			}
			if err := d.Store.CreateSnapshot(store.Snapshot{ID: "snap_1", GameID: "elden", BranchName: "main", IsSystemAuto: true,
				Timestamp: made.UTC().Format("2006-01-02T15:04:05.000Z"), Comment: mirrorPrefix + "Steam Deck (Auto backup)"}); err != nil {
				t.Fatal(err)
			}
			if _, err := d.Store.RecordActivity(store.ActivityEvent{AtMs: made.Add(c.arrived).UnixMilli(), GameID: "elden", Kind: store.ActivityReceived, Device: "Laptop"}); err != nil {
				t.Fatal(err)
			}
			report, err := d.Activity(0, "elden", 50)
			if err != nil || len(report.Games) != 1 {
				t.Fatalf("report %+v, %v", report, err)
			}
			if got := report.Games[0].LastPlayedOn; got != c.want {
				t.Errorf("last played on %q, want %q", got, c.want)
			}
		})
	}
}

// What a paired device told this one of its play sessions shows on the
// Activity page as time played there, and, when it ended later than anything
// here, as where the game was last played.
func TestActivity_TimePlayedOnEachDevice(t *testing.T) {
	d := newTestDaemon(t)
	s := d.Store
	if err := s.CreateGame(store.Game{ID: "elden", Name: "Elden Ring", SavePath: filepath.Join(t.TempDir(), "elden"), ActiveBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertPeer(store.Peer{ID: "deck", Name: "Steam Deck", DeviceType: "deck", Address: "192.0.2.5", Port: 8383, Status: "online"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	hour := time.Hour.Milliseconds()
	here := now.Add(-48 * time.Hour).UnixMilli()
	if err := s.AddPlaySession("elden", here, here+2*hour); err != nil {
		t.Fatal(err)
	}
	deckEnd := now.Add(-time.Hour).UnixMilli()
	if _, err := s.AddPeerPlaySessions("deck", []store.PlaySession{
		{GameID: "elden", StartedMs: deckEnd - 3*hour, EndedMs: deckEnd},
		{GameID: "elden", StartedMs: here - 10*hour, EndedMs: here - 9*hour},
	}, now); err != nil {
		t.Fatal(err)
	}

	report, err := d.Activity(0, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	var ga *GameActivity
	for i := range report.Games {
		if report.Games[i].GameID == "elden" {
			ga = &report.Games[i]
		}
	}
	if ga == nil {
		t.Fatal("Elden Ring is not in the report")
	}
	if ga.LastPlayedOn != "Steam Deck" || ga.LastPlayedAt != deckEnd {
		t.Fatalf("last played %q at %d, want the Steam Deck at %d", ga.LastPlayedOn, ga.LastPlayedAt, deckEnd)
	}
	if ga.PlaytimeMs != 2*hour || ga.Sessions != 1 {
		t.Fatalf("played here %d ms in %d sessions, want 2 h in 1: this device's own totals are unchanged", ga.PlaytimeMs, ga.Sessions)
	}
	if len(ga.Devices) != 2 || !ga.Devices[0].Here || ga.Devices[0].PlaytimeMs != 2*hour {
		t.Fatalf("devices = %+v, want this one first with 2 h", ga.Devices)
	}
	if deck := ga.Devices[1]; deck.Device != "Steam Deck" || deck.PlaytimeMs != 4*hour || deck.Sessions != 2 {
		t.Fatalf("the deck = %+v, want 4 h in 2 sessions", deck)
	}

	played := 0
	for _, it := range report.Items {
		if it.Kind == "played" && it.Device == "Steam Deck" {
			played++
		}
	}
	if played != 2 {
		t.Fatalf("%d sessions on the deck in the timeline, want 2", played)
	}
}

// A game whose program OpenSave does not know has no play sessions. A save
// that changed here then says it was played here, as one that arrived says it
// was played there; a copy kept before a sync replaced the save says nothing.
func TestActivity_LastPlayedHereWithoutASession(t *testing.T) {
	arrived := time.Now().Add(-time.Hour)
	for name, c := range map[string]struct {
		at      time.Duration // after the save from the Laptop arrived
		comment string
		safety  bool
		want    string
	}{
		"changed here since":       {10 * time.Minute, snapshot.SaveChanged, false, ""},
		"changed here before that": {-10 * time.Minute, snapshot.SaveChanged, false, "Laptop"},
		"a copy kept since":        {10 * time.Minute, "before sync replaced local files", true, "Laptop"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newTestDaemon(t)
			if err := d.Store.CreateGame(store.Game{ID: "elden", Name: "Elden Ring", SavePath: filepath.Join(t.TempDir(), "elden"), ActiveBranch: "main"}); err != nil {
				t.Fatal(err)
			}
			at := arrived.Add(c.at)
			if err := d.Store.CreateSnapshot(store.Snapshot{ID: "snap_1", GameID: "elden", BranchName: "main", IsSystemAuto: true, Safety: c.safety,
				Timestamp: at.UTC().Format("2006-01-02T15:04:05.000Z"), Comment: c.comment}); err != nil {
				t.Fatal(err)
			}
			if _, err := d.Store.RecordActivity(store.ActivityEvent{AtMs: arrived.UnixMilli(), GameID: "elden", Kind: store.ActivityReceived, Device: "Laptop"}); err != nil {
				t.Fatal(err)
			}
			report, err := d.Activity(0, "elden", 50)
			if err != nil || len(report.Games) != 1 {
				t.Fatalf("report %+v, %v", report, err)
			}
			g := report.Games[0]
			wantAt := arrived.UnixMilli()
			if c.want == "" {
				wantAt = at.UnixMilli()
			}
			if g.LastPlayedOn != c.want || g.LastPlayedAt != wantAt {
				t.Errorf("last played on %q at %d, want %q at %d", g.LastPlayedOn, g.LastPlayedAt, c.want, wantAt)
			}
		})
	}
}
