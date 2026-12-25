package syncengine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/store"
)

func TestLeftSince(t *testing.T) {
	for _, c := range []struct {
		name            string
		agreed, base    string // by the peer's account, and by this device's
		held            []string
		current, before string
	}{
		{"nothing since", "x", "x", nil, "x", ""},
		{"one more", "x", "x", []string{"y"}, "y", ""},
		{"on the way to it", "x", "x", []string{"half", "y"}, "y", "half"},
		{"put back to what was agreed on", "x", "x", []string{"y", "x"}, "x", "y"},
		{"agreed on y since, which it has not recorded", "x", "y", []string{"half", "y", "z"}, "z", ""},
		{"agreed on what it is at, which it has not recorded", "x", "y", []string{"half", "y"}, "y", ""},
		{"agreed on something this device has no record of", "x", "never", []string{"y", "z"}, "z", "y"},
	} {
		got := leftSince(store.Agreement{Hash: c.agreed, Since: c.held}, c.base, c.current)
		if want := []string{c.before}; c.before == "" && len(got) != 0 || c.before != "" && !slices.Equal(got, want) {
			t.Errorf("%s: left %q, want %q", c.name, got, c.before)
		}
	}
	if got := leftSince(store.Agreement{}, "x", "y"); len(got) != 0 {
		t.Errorf("of a peer that says nothing: %q", got)
	}
}

// Part-way through a change from another device, a save lacks what that change
// deletes and has not got the rest. A third device tells from the state it was
// at before, unless it has something of what was deleted itself.
func TestWhoIsBehind_ADeletionAskedForByAThird(t *testing.T) {
	m := func(files ...string) delta.Manifest {
		out := delta.Manifest{Files: map[string]delta.FileEntry{}}
		for _, f := range files {
			out.Files[f[:1]] = delta.FileEntry{Hash: f}
		}
		return out
	}
	hash := func(m delta.Manifest) string { return m.RootHash(delta.PrimaryRoot) }
	first, second := m("a1"), m("a1", "b1") // agreed on, and then taken by both
	partWay, whole := m("a1"), m("a2")      // b deleted, and then a changed
	partWay.Dirs = []string{"d"}            // not the very state agreed on
	stillHasIt := m("a2", "b2")
	// Two deletions, the first of them agreed on by both and b written anew
	// since: only the second is still to be told from a change.
	three := m("a1", "b1", "c1")
	bAnew := m("a2", "b2")

	for _, c := range []struct {
		name  string
		local delta.Manifest
		asked []AskedToDelete
		want  sideBehind
	}{
		{"it has the whole change", whole, []AskedToDelete{{hash(second), []string{"b"}}}, peerBehind},
		{"it has gone on from the deleted file", stillHasIt, []AskedToDelete{{hash(second), []string{"b"}}}, unknownBehind},
		{"it had the first of two deletions, and wrote that file anew", bAnew,
			[]AskedToDelete{{hash(three), []string{"b", "c"}}, {hash(first), []string{"c"}}}, peerBehind},
	} {
		env := setupEngine(t)
		for _, held := range []delta.Manifest{first, second, c.local} {
			env.engine.noteHeld("game1", "", held)
			if hash(held) == hash(first) {
				_ = env.store.SetAgreedHash("game1", env.peer.ID, hash(first))
			}
		}
		theirs := Agreed{store.Agreement{Hash: hash(first), Count: 1, Since: []string{hash(second), hash(partWay)}},
			c.asked}
		got := env.engine.whoIsBehind(t.Context(), "game1", env.peer, "", hash(first), c.local, partWay,
			ManifestResponse{Agreed: map[string]Agreed{"": theirs}})
		if got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Deletions asked for by others are told apart from what the game does, one
// by one, and a change of the game's ends that.
func TestAskedToDelete(t *testing.T) {
	env := setupEngine(t)
	save := delta.Manifest{Files: map[string]delta.FileEntry{"a": {Hash: "1"}, "b": {Hash: "2"}, "c": {Hash: "3"}}}
	env.engine.noteHeld("game1", "", save)
	before := save.RootHash(delta.PrimaryRoot)
	for i, p := range []string{"a", "b"} {
		env.engine.noteGone("game1", "", p)
		env.engine.noteHeld("game1", "", save) // read before it went
		delete(save.Files, p)
		env.engine.noteHeld("game1", "", save)
		got := env.engine.askedToDelete("game1", "")
		if len(got) != i+1 || got[0].Before != before || !slices.Equal(got[0].Lost, []string{"a", "b"}[:i+1]) ||
			!slices.Equal(got[i].Lost, []string{p}) {
			t.Errorf("after %s: %+v", p, got)
		}
	}
	save.Files["c"] = delta.FileEntry{Hash: "4"}
	env.engine.noteHeld("game1", "", save)
	if got := env.engine.askedToDelete("game1", ""); len(got) != 0 {
		t.Errorf("after the game saved: %+v", got)
	}
}

// An empty folder is a state like any other where it was emptied on purpose,
// and only there.
func TestWhoIsBehind_AnEmptiedSave(t *testing.T) {
	old, anew := delta.Manifest{Files: map[string]delta.FileEntry{"a": {Hash: "1"}}}, delta.Manifest{Files: map[string]delta.FileEntry{"a": {Hash: "2"}}}
	hash := func(m delta.Manifest) string { return m.RootHash(delta.PrimaryRoot) }
	for _, c := range []struct {
		name        string
		emptiedHere bool
		meant       bool
		want        sideBehind
	}{
		{"here, on purpose", true, true, thisBehind},
		{"here", true, false, unknownBehind},
		{"on the peer, on purpose", false, true, peerBehind},
		{"on the peer", false, false, unknownBehind},
	} {
		env := setupEngine(t)
		theirs := []string{hash(delta.Manifest{})}
		local, remote, ours := delta.Manifest{}, anew, []delta.Manifest{{}}
		if c.emptiedHere {
			theirs = append(theirs, hash(anew))
			if c.meant {
				if err := env.store.SetDeletionHold("game1", store.HoldConfirmed, 1, nil); err != nil {
					t.Fatal(err)
				}
			}
		} else {
			local, remote, ours = anew, delta.Manifest{}, []delta.Manifest{{}, anew}
		}
		env.engine.noteHeld("game1", "", old)
		if err := env.store.SetAgreedHash("game1", env.peer.ID, hash(old)); err != nil {
			t.Fatal(err)
		}
		for _, m := range ours {
			env.engine.noteHeld("game1", "", m)
		}
		got := env.engine.whoIsBehind(t.Context(), "game1", env.peer, "", hash(old), local, remote, ManifestResponse{
			DeletionConfirmed: !c.emptiedHere && c.meant,
			Agreed:            map[string]Agreed{"": {Agreement: store.Agreement{Hash: hash(old), Count: 1, Since: theirs}}}})
		if got != c.want {
			t.Errorf("emptied %s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Two syncs crossed. Each device took what the other had at the same moment,
// and has that down as agreed on. Then this one was played on.
func TestWhoIsBehind_AfterTwoSyncsCrossed(t *testing.T) {
	m := func(hash string, dirs ...string) delta.Manifest {
		return delta.Manifest{Files: map[string]delta.FileEntry{"a": {Hash: hash}}, Dirs: dirs}
	}
	hash := func(m delta.Manifest) string { return m.RootHash(delta.PrimaryRoot) }
	had, took, playedOn := m("1", "empty"), m("1"), m("2")
	for _, c := range []struct {
		name  string
		since []string
		held  bool
		want  sideBehind
	}{
		{"the peer is still at it", nil, true, peerBehind},
		{"the peer has been played on, and gone back", []string{hash(m("3")), hash(had)}, true, unknownBehind},
		{"this device never held it", nil, false, unknownBehind},
	} {
		env := setupEngine(t)
		if c.held {
			env.engine.noteHeld("game1", "", had)
		}
		env.engine.noteHeld("game1", "", took)
		if err := env.store.SetAgreedHash("game1", env.peer.ID, hash(took)); err != nil {
			t.Fatal(err)
		}
		env.engine.noteHeld("game1", "", playedOn)
		got := env.engine.whoIsBehind(t.Context(), "game1", env.peer, "", hash(took), playedOn, had, ManifestResponse{
			Agreed: map[string]Agreed{"": {Agreement: store.Agreement{Hash: hash(had), Count: 1, Since: c.since}}}})
		if got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Every file of a save was deleted on purpose on the peer, where a new one has
// been started since. This device has deleted its files as well, at a third
// device's word: it is at a save the peer has gone on from.
func TestSync_ANewSaveAfterTheOldOneWasDeletedEverywhere(t *testing.T) {
	for _, meant := range []bool{true, false} {
		env := setupEngine(t)
		write(t, env.localDir, "slot1.sav", "old")
		write(t, env.localDir, "slot2.sav", "old")
		old, none := mustManifest(t, env.localDir), delta.Manifest{}
		if err := env.store.SetAgreedHash("game1", env.peer.ID, old.ManifestHash()); err != nil {
			t.Fatal(err)
		}
		if err := env.store.SetSyncState("game1", env.peer.ID, []string{"slot1.sav", "slot2.sav"}, nil); err != nil {
			t.Fatal(err)
		}
		env.engine.noteHeld("game1", "", old)
		for _, f := range []string{"slot1.sav", "slot2.sav"} {
			if err := os.Remove(filepath.Join(env.localDir, f)); err != nil {
				t.Fatal(err)
			}
		}
		if meant {
			if err := env.store.SetDeletionHold("game1", store.HoldConfirmed, 1, map[string][]string{"": {"slot1.sav", "slot2.sav"}}); err != nil {
				t.Fatal(err)
			}
		}
		write(t, env.remoteDir, "slot1.sav", "new")
		env.transport.agreed = map[string]Agreed{"": {Agreement: store.Agreement{Hash: old.ManifestHash(), Count: 1,
			Since: []string{none.ManifestHash(), mustManifest(t, env.remoteDir).ManifestHash()}}}}

		res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFile(env.remoteDir, "slot1.sav") {
			t.Errorf("meant %v: the new save was deleted on the peer", meant)
		}
		if meant && (res.Status == "conflict" || !hasFile(env.localDir, "slot1.sav")) {
			t.Errorf("the new save was not taken: %+v", res)
		}
	}
}

// This device went back to a save from before, and the peer is still at a
// state on the way there from the one after it. The save record says the
// peer's was made after the snapshot this device is at, as it was: the restore
// was undone. The states the two have held know better, and are asked first.
func TestSync_TheStatesHeldAreAskedBeforeTheSaveRecord(t *testing.T) {
	r := setupRecord(t) // at v1, by its record the snapshot of it
	st, first := r.store, r.manifest(r.localDir).ManifestHash()
	write(t, r.remoteDir, "slot2.sav", "x")
	onTheWay := r.manifest(r.remoteDir).ManifestHash()
	write(t, r.remoteDir, "slot1.sav", "v2")
	agreed := r.manifest(r.remoteDir).ManifestHash()
	if err := os.Remove(filepath.Join(r.remoteDir, "slot1.sav")); err != nil {
		t.Fatal(err)
	}
	for _, hash := range []string{first, agreed} {
		if err := st.NoteHeld("game1", "", hash); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetAgreedHash("game1", r.peer.ID, agreed); err != nil {
		t.Fatal(err)
	}
	for _, hash := range []string{onTheWay, first} {
		if err := st.NoteHeld("game1", "", hash); err != nil {
			t.Fatal(err)
		}
	}
	r.transport.agreed = map[string]Agreed{"": {Agreement: store.Agreement{Hash: agreed, Count: 1, Since: []string{onTheWay}}}}
	r.transport.record = &SaveRecord{Snapshot: "snap_9000000000000", Chain: []string{r.snap.ID, "snap_9000000000000"}}

	if _, err := r.engine.SyncWithPeer(context.Background(), "game1", r.peer); err != nil {
		t.Fatal(err)
	}
	if got := r.manifest(r.localDir).ManifestHash(); got != first {
		t.Error("the save gone back to was replaced by one it had left")
	}
	if r.transport.pullTriggers == 0 {
		t.Error("the peer was not asked to take the save gone back to")
	}
}

// The peer took a file and deleted it again, and is back at the save this
// device never left. A third device that still has the file is behind.
func TestSync_InSyncTakesOverHowThePeerCameToTheSave(t *testing.T) {
	env := setupEngine(t)
	write(t, env.localDir, "slot1.sav", "v1")
	write(t, env.remoteDir, "slot1.sav", "v1")
	same := mustManifest(t, env.localDir).ManifestHash()
	if err := env.store.NoteHeld("game1", "", same); err != nil {
		t.Fatal(err)
	}
	for _, peer := range []string{env.peer.ID, "third"} {
		if err := env.store.SetAgreedHash("game1", peer, same); err != nil {
			t.Fatal(err)
		}
	}
	env.transport.agreed = map[string]Agreed{"": {Agreement: store.Agreement{Hash: same, Count: 1, Since: []string{"with the file", same}}}}
	if _, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil {
		t.Fatal(err)
	}
	if got := env.store.AgreementWith("game1", "third", "").Since; !slices.Equal(got, []string{"with the file", same}) {
		t.Errorf("since the agreement with the third device: %q", got)
	}
	if got := env.store.AgreementWith("game1", env.peer.ID, "").Since; len(got) != 0 {
		t.Errorf("since the agreement with the peer, just made: %q", got)
	}
}

// Both took a save from a third device. The peer has recorded it as agreed on,
// this device has not yet, and both have counted as many agreements. The peer
// is played on: it carries on from the save here. Unless it has held the save
// agreed on here since its own: then this device can have gone back to it.
func TestSync_AsManyAgreementsOnTwoStates(t *testing.T) {
	for _, c := range []struct {
		held, want string
	}{{"three", "updated"}, {"one three", "conflict"}} {
		t.Run(c.held, func(t *testing.T) {
			env := setupEngine(t)
			hash := map[string]string{}
			for _, save := range []string{"three", "one", "two"} {
				write(t, env.remoteDir, "a.sav", save)
				hash[save] = manifestIn(t, env.remoteDir).ManifestHash()
			}
			for _, dir := range []string{env.localDir, env.remoteDir} {
				write(t, dir, "a.sav", "one")
			}
			if res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil || res.Status != "in_sync" {
				t.Fatalf("setup: %+v, %v", res, err)
			}
			agreed := env.store.AgreementWith("game1", env.peer.ID, "")
			write(t, env.localDir, "a.sav", "two")
			write(t, env.remoteDir, "a.sav", "three")
			var since []string
			for _, save := range strings.Fields(c.held) {
				since = append(since, hash[save])
			}
			env.transport.agreed = map[string]Agreed{"": {Agreement: store.Agreement{Hash: hash["two"], Count: agreed.Count, Since: since}}}
			if res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer); err != nil || res.Status != c.want {
				t.Errorf("got %+v, %v, want %s", res, err, c.want)
			}
		})
	}
}

// The peer is part-way through deletions this device asked for: a state only
// the peer has held. It then takes the save here and is played on, before its
// report arrives.
func TestSync_AfterAStateOnlyThePeerHasHeld(t *testing.T) {
	env := setupEngine(t)
	for _, dir := range []string{env.localDir, env.remoteDir} {
		for _, f := range []string{"a.sav", "gone1.sav", "gone2.sav"} {
			write(t, dir, f, "one")
		}
	}
	sync := func(want string) {
		t.Helper()
		res, err := env.engine.SyncWithPeer(t.Context(), "game1", env.peer)
		if err != nil || res.Status != want {
			t.Fatalf("got %+v, %v, want %s", res, err, want)
		}
	}
	remove := func(dir, f string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	sync("in_sync")
	env.transport.takesDeletions = true
	first := env.store.AgreementWith("game1", env.peer.ID, "")

	remove(env.localDir, "gone1.sav")
	remove(env.localDir, "gone2.sav")
	write(t, env.localDir, "a.sav", "two")
	remove(env.remoteDir, "gone1.sav")
	env.transport.agreed = map[string]Agreed{"": {
		Agreement: store.Agreement{Hash: first.Hash, Count: first.Count, Since: []string{manifestIn(t, env.remoteDir).ManifestHash()}},
		Asked:     []AskedToDelete{{Before: first.Hash, Lost: []string{"gone1.sav"}}},
	}}
	sync("triggered_peer_pull")
	here, now := manifestIn(t, env.localDir).ManifestHash(), env.store.AgreementWith("game1", env.peer.ID, "")
	if now.Hash != manifestIn(t, env.remoteDir).ManifestHash() || !slices.Equal(now.Since, []string{here}) {
		t.Errorf("agreed on %+v, want the peer's save, and %s held since", now, here)
	}

	remove(env.remoteDir, "gone2.sav")
	write(t, env.remoteDir, "a.sav", "three")
	env.transport.agreed = map[string]Agreed{"": {Agreement: store.Agreement{Hash: here, Count: now.Count + 1, Since: []string{manifestIn(t, env.remoteDir).ManifestHash()}}}}
	sync("updated")
}
