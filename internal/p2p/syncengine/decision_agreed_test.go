package syncengine

import (
	"slices"
	"testing"

	"github.com/opensave/opensave/internal/delta"
)

// The state both last agreed on says what was shared, and the record of shared
// files, which can still name a file deleted since, does not overrule it.
func TestCompute_TheAgreedStateOverrulesTheRecordOfSharedFiles(t *testing.T) {
	m := func(files ...string) delta.Manifest {
		out := delta.Manifest{Files: map[string]delta.FileEntry{}}
		for i := 0; i < len(files); i += 2 {
			out.Files[files[i]] = delta.FileEntry{Hash: files[i+1], MtimeMs: delta.Milli(i)}
		}
		return out
	}
	agreed, moved := m("a", "1"), m("a", "1", "b", "written anew")
	record := toSet([]string{"a", "b"}) // b was shared, and then deleted
	is := func(what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}

	d := ComputeWithDeletions(moved, agreed, record, nil, agreed.ManifestHash(), nil)
	is("written here: pushed", d.FilesToPush, "b")
	is("written here: deleted here", d.FilesToDeleteLocally)

	d = ComputeWithDeletions(agreed, moved, record, nil, agreed.ManifestHash(), nil)
	is("written there: pulled", d.FilesToPull, "b")
	is("written there: deleted there", d.FilesToDeleteOnPeer)

	// Deleted here after it was agreed on, and recorded with what it held in a
	// snapshot from before that.
	old := map[string]DeletedRecord{"b": {Hash: "from before"}}
	d = ComputeWithDeletions(agreed, moved, record, nil, moved.ManifestHash(), old)
	is("deleted here: deleted there", d.FilesToDeleteOnPeer, "b")
	is("deleted here: pulled", d.FilesToPull)

	// The peer has moved too: what it holds is not what was deleted.
	d = ComputeWithDeletions(agreed, moved, record, nil, "", old)
	is("deleted here, changed there: pulled", d.FilesToPull, "b")
}

// A deletion a third device asked for goes on to the peer, whether that is at
// the state agreed on with it or has changed another file since: the deleted
// one was fetched back from there.
func TestCompute_AThirdDevicesDeletionIsPassedOn(t *testing.T) {
	agreed := delta.Manifest{Files: map[string]delta.FileEntry{"a": {Hash: "1"}, "b": {Hash: "2"}}}
	here := delta.Manifest{Files: map[string]delta.FileEntry{"a": {Hash: "1"}}}
	changed := delta.Manifest{Files: map[string]delta.FileEntry{"a": {Hash: "3"}, "b": {Hash: "2"}}}
	base := agreed.ManifestHash()
	for name, remote := range map[string]delta.Manifest{"unchanged": agreed, "changed": changed} {
		d := compute(here, remote, toSet([]string{"a", "b"}), nil, base, directionBase(base, agreed, here), nil)
		if !slices.Equal(d.FilesToDeleteOnPeer, []string{"b"}) || slices.Contains(d.FilesToPull, "b") {
			t.Errorf("peer %s: deletes %q there and pulls %q, want b deleted", name, d.FilesToDeleteOnPeer, d.FilesToPull)
		}
		if name == "changed" && !slices.Equal(d.FilesToPull, []string{"a"}) {
			t.Errorf("peer changed: pulls %q, want a", d.FilesToPull)
		}
	}
}
