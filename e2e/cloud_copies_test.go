package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opensave/opensave/internal/snapshot"
	"github.com/opensave/opensave/testutil"
	xwebdav "golang.org/x/net/webdav"
)

// Two paired devices that back up to the same place. Each snapshot is on both
// of them after a sync, and both used to send it: Google Drive, where any number
// of files can have one name, kept two of everything, and a WebDAV server was
// asked for the same archives over and over to compare them.

// fakeDrive keeps files the way Google Drive does: by id, with names that need
// not be unique.
type fakeDrive struct {
	mu       sync.Mutex
	url      string
	n        int
	names    map[string]string // id → name
	bodies   map[string][]byte
	made     map[string]time.Time
	sessions map[string]string // upload session → name
}

func newFakeDrive(t *testing.T) *fakeDrive {
	d := &fakeDrive{names: map[string]string{}, bodies: map[string][]byte{}, made: map[string]time.Time{}, sessions: map[string]string{}}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	d.url = srv.URL
	return d
}

func (d *fakeDrive) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case strings.HasPrefix(r.URL.Path, "/upload/"):
		var meta struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&meta)
		d.n++
		id := fmt.Sprintf("s%d", d.n)
		d.sessions[id] = meta.Name
		w.Header().Set("Location", d.url+"/session/"+id)
	case strings.HasPrefix(r.URL.Path, "/session/"):
		id := path.Base(r.URL.Path)
		d.bodies[id], _ = io.ReadAll(r.Body)
		d.names[id], d.made[id] = d.sessions[id], time.Now()
	case r.URL.Path == "/drive/v3/files":
		files := []map[string]string{}
		q := r.URL.Query().Get("q")
		for id, name := range d.names {
			if strings.HasPrefix(q, "name = '") && !strings.HasPrefix(q, "name = '"+name+"'") {
				continue
			}
			files = append(files, map[string]string{"id": id, "name": name, "size": fmt.Sprint(len(d.bodies[id])),
				"createdTime": d.made[id].UTC().Format("2006-01-02T15:04:05.000Z")})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
	case strings.HasPrefix(r.URL.Path, "/drive/v3/files/"):
		id := path.Base(r.URL.Path)
		if r.Method == http.MethodDelete {
			delete(d.names, id)
			delete(d.bodies, id)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write(d.bodies[id])
	}
}

// snapshots counts the files of each name, heads aside.
func (d *fakeDrive) snapshots() map[string]int {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]int{}
	for _, name := range d.names {
		if _, _, _, ok := snapshot.ParseExportEntryName(name); ok {
			out[name]++
		}
	}
	return out
}

// playInTurns has both devices play, one after the other, each save reaching
// the other one.
func playInTurns(t *testing.T, a, b *testutil.TestDaemon, game string, rounds int) {
	t.Helper()
	for i := 0; i < rounds; i++ {
		from, to := a, b
		if i%2 == 1 {
			from, to = b, a
		}
		want := strings.Repeat(fmt.Sprintf("round %d ", i), 40)
		time.Sleep(60 * time.Millisecond) // ids are milliseconds
		from.WriteSave("slot1.sav", want)
		if !testutil.WaitFor(60*time.Second, func() bool { return to.ReadSave("slot1.sav") == want }) {
			t.Fatalf("round %d never reached the other device", i)
		}
		testutil.SettleSync(t, game, a, b)
	}
}

// nothingOwed waits for both devices to have nothing left to send, looking at
// the cloud as they do every few minutes.
func nothingOwed(t *testing.T, devices ...*testutil.TestDaemon) {
	t.Helper()
	for _, d := range devices {
		if !testutil.WaitFor(30*time.Second, func() bool {
			d.API(http.MethodPost, "/api/cloud/check", nil, nil)
			owed, err := d.Daemon.Store.CloudRetries()
			return err == nil && len(owed) == 0
		}) {
			owed, _ := d.Daemon.Store.CloudRetries()
			t.Errorf("%s still has uploads to send: %+v", d.Name(), owed)
		}
		for _, line := range d.Daemon.Log.History() {
			if strings.Contains(line.Message, "cloud upload of") && strings.Contains(line.Message, "failed") {
				t.Errorf("%s: %s", d.Name(), line.Message)
			}
		}
	}
}

func TestCloudCopies_PairedDevicesSendEachSnapshotToDriveOnce(t *testing.T) {
	a, b, game := pairedTracking(t, "DriveOnce")
	drive := newFakeDrive(t)
	for _, d := range []*testutil.TestDaemon{a, b} {
		cfg, err := d.Daemon.Store.GetCloudConfig()
		if err != nil {
			t.Fatal(err)
		}
		cfg.Enabled, cfg.Provider, cfg.FolderID, cfg.AccessToken, cfg.ExpiryTimeMs = true, "google_drive", "folder", "token", time.Now().Add(time.Hour).UnixMilli()
		if err := d.Daemon.Store.UpdateCloudConfig(cfg); err != nil {
			t.Fatal(err)
		}
		d.Daemon.Cloud.Endpoints.GoogleAPI, d.Daemon.Cloud.Endpoints.GoogleUpload = drive.url, drive.url
		// Each says it backs up here, as it has since its first upload.
		d.API(http.MethodPost, "/api/cloud/sync-local/"+game, nil, nil)
	}

	playInTurns(t, a, b, game, 4)
	nothingOwed(t, a, b)

	got := drive.snapshots()
	if len(got) < 5 {
		t.Errorf("only %d snapshots reached Drive: %v", len(got), got)
	}
	for name, n := range got {
		if n > 1 {
			t.Errorf("%s is on Drive %d times", name, n)
		}
	}
}

func TestCloudCopies_PairedDevicesDoNotReadEachOthersCopiesBack(t *testing.T) {
	a, b, game := pairedTracking(t, "DavOnce")
	// In memory: on a folder, Windows refuses to rename a file another request
	// has open, which is the stand-in's trouble and not what this is about.
	files := &xwebdav.Handler{FileSystem: xwebdav.NewMemFS(), LockSystem: xwebdav.NewMemLS()}
	var mu sync.Mutex
	read := map[string]int{} // archives given out, by name; asking for one that is not there is cheap
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := &statusRecorder{ResponseWriter: w}
		files.ServeHTTP(answer, r)
		name := path.Base(r.URL.Path)
		if _, _, _, ok := snapshot.ParseExportEntryName(name); ok && r.Method == http.MethodGet && answer.status < 400 {
			mu.Lock()
			read[name]++
			mu.Unlock()
		}
	}))
	t.Cleanup(srv.Close)
	for _, d := range []*testutil.TestDaemon{a, b} {
		d.API(http.MethodPost, "/api/settings", map[string]any{
			"cloudSync": map[string]any{"enabled": true, "provider": "webdav", "url": srv.URL + "/"},
		}, nil)
		d.API(http.MethodPost, "/api/cloud/sync-local/"+game, nil, nil)
	}

	playInTurns(t, a, b, game, 4)
	nothingOwed(t, a, b)

	mu.Lock()
	defer mu.Unlock()
	for _, d := range []*testutil.TestDaemon{a, b} {
		// A cloud check that comes between a save being up and its being
		// announced looks at that copy, once, before it announces it.
		rec, _, err := d.Daemon.Store.GetCloudHead(game)
		if err != nil {
			t.Fatal(err)
		}
		if read[rec.File]--; read[rec.File] <= 0 {
			delete(read, rec.File)
		}
	}
	if len(read) > 0 {
		t.Errorf("archives were downloaded only to compare them: %v", read)
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// How many the cloud keeps, as the interface sets it: it asks first how many
// copies would go, those then go, and what is sent by hand keeps to it too.
func TestCloudCopies_KeepingFewerInTheCloud(t *testing.T) {
	a := testutil.NewTestDaemon(t, "KeepFewer")
	dir := useLocalCloud(t, a)
	a.WriteSave("slot1.sav", "start")
	game := a.TrackGame("Keep Fewer")
	for i := 0; i < 5; i++ {
		time.Sleep(30 * time.Millisecond)
		a.WriteSave("slot1.sav", fmt.Sprintf("progress %d", i))
		if _, err := a.Daemon.Snapshots.Create(game, "", true); err != nil {
			t.Fatal(err)
		}
	}
	a.API(http.MethodPost, "/api/games/"+game+"/snapshot", map[string]string{"comment": "before the boss"}, nil)
	held := func() int {
		t.Helper()
		snaps, err := a.Daemon.Store.ListSnapshots(game, "main")
		if err != nil {
			t.Fatal(err)
		}
		return len(snaps)
	}
	all := held()
	if !testutil.WaitFor(30*time.Second, func() bool { return len(cloudSnapshots(t, dir)) == all }) {
		t.Fatalf("the cloud has %d of %d snapshots", len(cloudSnapshots(t, dir)), all)
	}

	var plan struct{ Copies, Bytes int64 }
	a.API(http.MethodGet, "/api/cloud/tidy-plan?keep=2", nil, &plan)
	if want := int64(all - 3); plan.Copies != want || plan.Bytes == 0 {
		t.Errorf("keeping 2 would delete %+v, want %d copies", plan, want)
	}
	if code := a.APIStatus(http.MethodGet, "/api/cloud/tidy-plan?keep=lots", nil, nil); code != http.StatusBadRequest {
		t.Errorf("a plan for no number answered %d", code)
	}
	if code := a.APIStatus(http.MethodPost, "/api/settings", map[string]any{"cloudKeep": -2}, nil); code != http.StatusBadRequest {
		t.Errorf("keeping -2 answered %d", code)
	}
	// While it is off nobody can say what lowering it would delete later.
	a.API(http.MethodPost, "/api/settings", map[string]any{"cloudSync": map[string]any{"enabled": false}}, nil)
	if code := a.APIStatus(http.MethodGet, "/api/cloud/tidy-plan?keep=2", nil, nil); code != http.StatusConflict {
		t.Errorf("a plan with cloud backup off answered %d", code)
	}
	a.API(http.MethodPost, "/api/settings", map[string]any{"cloudSync": map[string]any{"enabled": true}}, nil)

	var saved struct{ CloudKeep int }
	a.API(http.MethodPost, "/api/settings", map[string]any{"cloudKeep": 2}, &saved)
	if saved.CloudKeep != 2 {
		t.Errorf("the setting reads %d after being set to 2", saved.CloudKeep)
	}
	if !testutil.WaitFor(20*time.Second, func() bool { return len(cloudSnapshots(t, dir)) == 3 }) {
		t.Fatalf("after keeping 2 the cloud has %v, want 2 and the one taken by hand", cloudSnapshots(t, dir))
	}
	if here := held(); here != all {
		t.Errorf("this device has %d snapshots, want all %d", here, all)
	}

	// Emptied, then filled again by hand.
	a.API(http.MethodPost, "/api/cloud/delete-game/"+game, nil, nil)
	var sent struct{ Uploaded, Skipped int }
	a.API(http.MethodPost, "/api/cloud/sync-local/"+game, nil, &sent)
	if sent.Uploaded != 3 || len(cloudSnapshots(t, dir)) != 3 {
		t.Errorf("sent %+v and the cloud has %v, want 2 and the one taken by hand", sent, cloudSnapshots(t, dir))
	}
}

// The same from the terminal, which says what would go before it goes.
func TestCLI_CloudKeep(t *testing.T) {
	c := newCLI(t)
	c.startDaemon()
	cloudDir := c.saveDir("cloud", nil)
	c.mustRun("cloud", "setup", "local", "--path", cloudDir)
	dir := c.saveDir("keepgame", map[string]string{"slot1.sav": "start"})
	c.mustRun("add", "Keep Game", dir)
	if out := c.mustRun("cloud", "keep"); !strings.Contains(out, "as many automatic snapshots of a game as this device") {
		t.Errorf("a new device says it keeps:\n%s", out)
	}
	c.mustFail("cloud", "keep", "0")
	c.mustFail("cloud", "keep", "-3")
	c.mustFail("cloud", "keep", "some")

	c.mustRun("cloud", "keep", "5")
	if out := c.mustRun("cloud", "status"); !strings.Contains(out, "the newest 5 automatic snapshots of a game") {
		t.Errorf("`cloud status` does not say what the cloud keeps:\n%s", out)
	}
	var now struct{ CloudKeep int }
	if err := json.Unmarshal([]byte(c.mustRun("cloud", "keep", "--json")), &now); err != nil || now.CloudKeep != 5 {
		t.Errorf("`cloud keep --json` says %+v (%v), want 5", now, err)
	}
	c.mustRun("cloud", "keep", "like-here")
	c.mustRun("cloud", "keep", "all")
	if out := c.mustRun("cloud", "keep"); !strings.Contains(out, "every automatic snapshot") {
		t.Errorf("after `cloud keep all`:\n%s", out)
	}
}
