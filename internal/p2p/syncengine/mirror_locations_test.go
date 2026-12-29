package syncengine

import (
	"testing"

	"github.com/opensave/opensave/internal/delta"
)

// The copy kept of a save that came from another device holds that save, in
// every location. It was made as soon as the main folder had arrived, before
// any other: going back to it put the settings from before the sync beside the
// save from after it. And being no snapshot of the peer's, it never went up to
// the cloud either.
func TestMirror_HoldsWhatEveryLocationWasGiven(t *testing.T) {
	const theirs = "snap_9000000000000"
	env := setupEngine(t)
	here, there := t.TempDir(), t.TempDir()
	env.engine.Transport = &rootsTransport{fakeTransport: env.transport, roots: map[string]string{"config": there}}
	if err := env.store.AddGameRoot("game1", "config", here); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{env.localDir, env.remoteDir} {
		write(t, dir, "save.dat", "v1")
	}
	for _, dir := range []string{here, there} {
		write(t, dir, "settings.ini", "easy")
	}
	syncGame(t, env, "in_sync")

	var sent []string
	env.engine.Snapshots.OnUpload = func(_, remoteName string) { sent = append(sent, remoteName) }
	told := 0
	env.engine.Progress.OnSyncConfirmed = func(string) {
		if _, err := env.store.GetSnapshot(theirs); err == nil {
			told++
		}
	}
	write(t, env.remoteDir, "save.dat", "v2")
	write(t, there, "settings.ini", "hard")
	env.transport.record = &SaveRecord{Snapshot: theirs, Chain: []string{theirs}, Exact: true}
	syncGame(t, env, "updated")
	if got := readFile(t, here, "settings.ini"); got != "hard" {
		t.Fatalf("setup: settings.ini here is %q", got)
	}

	kept, err := env.store.SnapshotFiles(theirs)
	if err != nil {
		t.Fatal(err)
	}
	hashes := map[string]string{}
	for _, f := range kept {
		hashes[f.Root+"/"+f.Path] = f.Hash
	}
	for root, dir := range map[string]string{delta.PrimaryRoot: env.localDir, "config": here} {
		m, err := delta.BuildManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		for p, f := range m.Files {
			if hashes[root+"/"+p] != f.Hash {
				t.Errorf("the copy kept holds another version of %q in %q than the save it is of", p, root)
			}
		}
	}
	up := 0
	for _, n := range sent {
		if n == "game1__main__"+theirs+".zip" {
			up++
		}
	}
	if up != 1 {
		t.Errorf("uploaded %v, want the save that arrived once", sent)
	}
	if told == 0 {
		t.Error("nothing said that the history had changed, once it had")
	}
}
