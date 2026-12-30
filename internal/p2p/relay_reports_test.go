package p2p

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/e2ee"
	"github.com/opensave/opensave/internal/p2p/syncengine"
	"github.com/opensave/opensave/internal/store"
)

// Sync reports over the relay. "from" is whatever the sender writes and every
// device in the room receives every frame, so what these stand for is anyone
// with the room code: they can write a report of their own in a paired
// device's name, and send one of its real reports again.

// reportFixture is B of raceFixture, paired with a real device A that builds
// the reports. B's view of A's save stays deviceA's.
type reportFixture struct {
	*raceFixture
	w  *WanClient // B's
	aw *WanClient // A's
	// logged is what B wrote to its log.
	logged *[]string
}

func newReportFixture(t *testing.T, withExtra bool) *reportFixture {
	t.Helper()
	refreshInLine(t, true)
	return pairForReports(t, newRaceFixture(t, withExtra))
}

// pairForReports gives B a real device A to hear from over the relay.
func pairForReports(t *testing.T, b *raceFixture) *reportFixture {
	t.Helper()
	f := &reportFixture{raceFixture: b, logged: &[]string{}}
	f.e.Log = func(level, msg string) { *f.logged = append(*f.logged, msg) }
	f.w = &WanClient{engine: f.e}

	aStore := f.aE.Store
	f.aw = &WanClient{engine: f.aE}
	if err := aStore.UpsertPeer(store.Peer{ID: f.w.localPeerID(), Name: "Device B", Address: "relay", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	pin := func(on *store.Store, peerID string, of *store.Store) {
		id, err := of.DeviceIdentity()
		if err != nil {
			t.Fatal(err)
		}
		if err := on.SetPeerPublicKey(peerID, e2ee.EncodeKey(id.Public)); err != nil {
			t.Fatal(err)
		}
		if err := on.MarkPeerAuthVerified(peerID, time.Now().UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	pin(aStore, f.w.localPeerID(), f.s)
	pin(f.s, f.peer.ID, aStore)
	return f
}

// report is one of A's, as A sends it.
func (f *reportFixture) report(eventType string, data map[string]any) RelayMessage {
	raw, _ := json.Marshal(data)
	return f.aw.buildSyncEvent(f.w.localPeerID(), f.gameID, eventType, raw)
}

// before251 is the same report from a build that seals its reports and does
// not sign them.
func before251(msg RelayMessage) RelayMessage {
	msg.Auth, msg.Nonce, msg.AuthMs = "", "", 0
	return msg
}

// forged is a report anyone in the room can write.
func (f *reportFixture) forged(eventType string, data map[string]any) RelayMessage {
	raw, _ := json.Marshal(data)
	return RelayMessage{
		Type: "sync-event", To: f.w.localPeerID(), From: f.peer.ID,
		GameID: f.gameID, EventType: eventType, Data: raw,
	}
}

func (f *reportFixture) receive(msg RelayMessage) {
	raw, _ := json.Marshal(msg) // as it travels
	var got RelayMessage
	_ = json.Unmarshal(raw, &got)
	f.w.handleMessage(context.Background(), got)
}

func (f *reportFixture) syncs(t *testing.T) string {
	t.Helper()
	res, err := f.e.Sync.SyncWithPeer(context.Background(), f.gameID, f.peer)
	if err != nil {
		t.Fatal(err)
	}
	return res.Status
}

func (f *reportFixture) refusals() int {
	n := 0
	for _, line := range *f.logged {
		if strings.HasPrefix(line, "refused a sync update") {
			n++
		}
	}
	return n
}

func pulled(names ...string) map[string]any { return map[string]any{"pulledFiles": names} }

func TestAForgedReportRecordsNothing(t *testing.T) {
	refused := map[string]func(*reportFixture) RelayMessage{
		"written by someone else": func(f *reportFixture) RelayMessage {
			return f.forged("sync-complete", pulled("only-here.sav"))
		},
		"with a made-up signature": func(f *reportFixture) RelayMessage {
			msg := f.forged("sync-complete", pulled("only-here.sav"))
			msg.Nonce, msg.AuthMs, msg.Auth = "n", time.Now().UnixMilli(), "bm90IGl0"
			return msg
		},
		"A's own, moved to another game": func(f *reportFixture) RelayMessage {
			other := f.aw.buildSyncEvent(f.w.localPeerID(), "another-game", "sync-complete", json.RawMessage(`{"pulledFiles":["only-here.sav"]}`))
			other.GameID = f.gameID
			return other
		},
		"A's own, made another event": func(f *reportFixture) RelayMessage {
			msg := f.report("sync-progress", pulled("only-here.sav"))
			msg.EventType = "sync-complete"
			return msg
		},
		"A's own, to a third device": func(f *reportFixture) RelayMessage {
			msg := f.report("sync-complete", pulled("only-here.sav"))
			key, err := f.aw.engine.requestAuthKey(f.w.localPeerID())
			if err != nil {
				panic(err)
			}
			msg.Auth = e2ee.RequestMAC(key, msg.From, "node_c", syncEventRoute+msg.GameID, msg.EventType, msg.SealedData, msg.Nonce, msg.AuthMs)
			return msg
		},
		"A's own, from an hour ago": func(f *reportFixture) RelayMessage {
			msg := f.report("sync-complete", pulled("only-here.sav"))
			key, err := f.aw.engine.requestAuthKey(f.w.localPeerID())
			if err != nil {
				panic(err)
			}
			msg.AuthMs -= time.Hour.Milliseconds()
			msg.Auth = e2ee.RequestMAC(key, msg.From, msg.To, syncEventRoute+msg.GameID, msg.EventType, msg.SealedData, msg.Nonce, msg.AuthMs)
			return msg
		},
	}
	for name, forge := range refused {
		t.Run(name, func(t *testing.T) {
			f := newReportFixture(t, false)
			refreshInLine(t, false) // the record of the report itself
			told := false
			f.e.Sync.Progress.OnSyncComplete = func(string, syncengine.ProgressEvent) { told = true }
			writeFile(t, filepath.Join(f.bDir, "only-here.sav"), "hours of play")

			f.receive(forge(f))

			if f.refusals() != 1 {
				t.Errorf("the report was not refused; log: %q", *f.logged)
			}
			if told {
				t.Error("the app was told of a sync that never was")
			}
			if slices.Contains(f.lineage(t, ""), "only-here.sav") {
				t.Error("a file only this device has was recorded as held by both")
			}
			f.syncs(t)
			if !f.has(f.bDir, "only-here.sav") {
				t.Error("the file was deleted")
			}
		})
	}
}

// No key from pairing, so nothing to check a report with. Such a pair cannot
// sync either.
func TestAReportFromADeviceWithoutAKeyIsRefused(t *testing.T) {
	refreshInLine(t, false)
	f := newRaceFixture(t, false)
	w := &WanClient{engine: f.e}
	for _, auth := range []string{"", "bm90IGl0"} {
		w.handleMessage(context.Background(), RelayMessage{
			Type: "sync-event", To: w.localPeerID(), From: f.peer.ID, GameID: f.gameID, EventType: "sync-complete",
			Data: []byte(`{"pulledFiles":["only-here.sav"]}`), Auth: auth, Nonce: "n", AuthMs: time.Now().UnixMilli(),
		})
	}
	if slices.Contains(f.lineage(t, ""), "only-here.sav") {
		t.Error("a report nothing can vouch for was recorded")
	}
}

// What the report is for: the files are recorded from it, before anything is
// asked of A.
func TestASignedReportIsRecordedAtOnce(t *testing.T) {
	f := newReportFixture(t, false)
	refreshInLine(t, false)
	writeFile(t, filepath.Join(f.bDir, "slot4.sav"), "four")

	f.receive(f.report("sync-complete", pulled("slot4.sav")))

	if f.refusals() != 0 {
		t.Fatalf("A's own report was refused: %q", *f.logged)
	}
	if !slices.Contains(f.lineage(t, ""), "slot4.sav") {
		t.Errorf("the file A took was not recorded: %v", f.lineage(t, ""))
	}
}

func TestASignedReportCountsOnce(t *testing.T) {
	f := newReportFixture(t, false)
	refreshInLine(t, false)
	times := 0
	f.e.Sync.Progress.OnSyncComplete = func(string, syncengine.ProgressEvent) { times++ }
	msg := f.report("sync-complete", pulled("slot1.sav"))

	f.receive(msg)
	f.receive(msg)
	f.receive(before251(msg)) // and with its signature taken off

	if times != 1 || f.refusals() != 2 {
		t.Errorf("taken %d times and refused %d times, want 1 and 2", times, f.refusals())
	}
}

// A device on a build before 2.5.1 does not sign its reports. They still have
// the two saves compared, which records what both hold, but the files they
// name are not taken from them: the frame may be an old one.
func TestAnOlderBuildsReportHasTheSavesCompared(t *testing.T) {
	f := newReportFixture(t, false)
	told := false
	f.e.Sync.Progress.OnSyncComplete = func(string, syncengine.ProgressEvent) { told = true }
	writeFile(t, filepath.Join(f.bDir, "slot4.sav"), "four")
	writeFile(t, filepath.Join(f.a.dir, "slot4.sav"), "four")
	writeFile(t, filepath.Join(f.bDir, "only-here.sav"), "hours of play")

	f.receive(before251(f.report("sync-complete", pulled("slot4.sav", "only-here.sav"))))

	if !told || f.refusals() != 0 {
		t.Fatalf("an older build's report was refused: %q", *f.logged)
	}
	if got := f.lineage(t, ""); !slices.Contains(got, "slot4.sav") || slices.Contains(got, "only-here.sav") {
		t.Errorf("recorded as shared: %v; want slot4.sav, which both have, and not only-here.sav", got)
	}
	f.syncs(t)
	if !f.has(f.bDir, "only-here.sav") {
		t.Error("the file only this device has was deleted")
	}
}

// An old "in sync" of A's, sent again once the save here has been put back to
// what it was then. Taken at its word it records that save as the one A has,
// and the next sync replaces it with A's without asking.
func TestAnOldInSyncReportDoesNotUndoARestore(t *testing.T) {
	for name, asSent := range map[string]func(RelayMessage) RelayMessage{
		"signed":                 func(m RelayMessage) RelayMessage { return m },
		"from before 2.5.1":      before251,
		"with its signature off": before251,
	} {
		t.Run(name, func(t *testing.T) {
			f := newReportFixture(t, false)
			was := f.s.GetAgreedHash(f.gameID, f.peer.ID)
			recorded := asSent(f.report("in-sync", map[string]any{"manifestHash": was}))
			if name != "from before 2.5.1" {
				f.receive(f.report("in-sync", map[string]any{"manifestHash": was}))
			}
			if name == "signed" {
				f.receive(recorded) // when A sent it
			}

			// A plays on and B takes it.
			later := time.Now().Add(2 * time.Second)
			played := filepath.Join(f.a.dir, "slot2.sav")
			writeFile(t, played, "A played on")
			if err := os.Chtimes(played, later, later); err != nil {
				t.Fatal(err)
			}
			if got := f.syncs(t); got != "updated" {
				t.Fatalf("setup: B did not take A's save: %s", got)
			}
			now := f.s.GetAgreedHash(f.gameID, f.peer.ID)

			writeFile(t, filepath.Join(f.bDir, "slot2.sav"), "two") // put back
			f.receive(recorded)
			for i := 0; i < 20; i++ { // the report is worked on in the background
				time.Sleep(25 * time.Millisecond)
				if f.s.GetAgreedHash(f.gameID, f.peer.ID) != now {
					t.Fatal("the save put back was recorded as the one A has")
				}
			}
			f.syncs(t)
			if got, _ := os.ReadFile(filepath.Join(f.bDir, "slot2.sav")); string(got) != "two" {
				t.Errorf("the save put back was replaced: %q", got)
			}
		})
	}
}

// Both saves the same, reported by either build: confirmed as such.
func TestAnInSyncReportIsConfirmed(t *testing.T) {
	for name, asSent := range map[string]func(RelayMessage) RelayMessage{
		"signed":            func(m RelayMessage) RelayMessage { return m },
		"from before 2.5.1": before251,
	} {
		t.Run(name, func(t *testing.T) {
			f := newReportFixture(t, false)
			hash := f.s.GetAgreedHash(f.gameID, f.peer.ID)
			confirmed := make(chan struct{}, 1)
			f.e.Sync.Progress.OnSyncConfirmed = func(string) { confirmed <- struct{}{} }

			f.receive(asSent(f.report("in-sync", map[string]any{"manifestHash": hash})))

			select {
			case <-confirmed:
			case <-time.After(20 * time.Second):
				t.Errorf("not confirmed; log: %q", *f.logged)
			}
		})
	}
}

// What travels, to a device of any build.
func TestASyncReportOnTheWire(t *testing.T) {
	f := newReportFixture(t, false)
	raw, err := json.Marshal(f.report("sync-complete", pulled("Saves/Someone/slot1.sav")))
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	_ = json.Unmarshal(raw, &sent)
	if sent["type"] != "sync-event" || sent["gameId"] != f.gameID || sent["eventType"] != "sync-complete" || sent["sealedData"] == nil {
		t.Errorf("a build before 2.5.1 cannot read this: %v", sent)
	}
	if sent["auth"] == nil || sent["nonce"] == nil || sent["authMs"] == nil {
		t.Errorf("not signed: %v", sent)
	}
	if strings.Contains(string(raw), "Someone") {
		t.Errorf("the file names can be read by the room: %s", raw)
	}
}
