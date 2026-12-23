package cloud

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/opensave/opensave/internal/store"
	xwebdav "golang.org/x/net/webdav"
)

// goneFS is a folder in which one file is gone by the time the server, having
// read the names, comes to look at it.
type goneFS struct {
	xwebdav.FileSystem
	gone  string
	times atomic.Int32 // how many more listings it happens to
}

func (f *goneFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (xwebdav.File, error) {
	if name == f.gone && f.times.Add(-1) >= 0 {
		return nil, os.ErrNotExist
	}
	return f.FileSystem.OpenFile(ctx, name, flag, perm)
}

// A server that breaks its list off says 207 all the same, and the part it sent
// reads as the whole.
func TestWebDAVListThatWasCutShort(t *testing.T) {
	mem := xwebdav.NewMemFS()
	for _, name := range []string{"/a.zip", "/b.zip", "/c.zip", "/d.zip"} {
		f, err := mem.OpenFile(context.Background(), name, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	fs := &goneFS{FileSystem: mem, gone: "/b.zip"}
	server := &xwebdav.Handler{FileSystem: fs, LockSystem: xwebdav.NewMemLS()}
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		server.ServeHTTP(w, r)
	}))
	defer srv.Close()
	p := webDAV{s: &Service{}, cfg: store.CloudConfig{URL: srv.URL + "/"}}

	fs.times.Store(1)
	files, err := p.list()
	if err != nil || len(files) != 4 {
		t.Errorf("after one broken list: %d files (%v), want all 4", len(files), err)
	}
	if asked.Load() != 2 {
		t.Errorf("asked %d times, want 2: the test proves nothing unless the first was broken", asked.Load())
	}

	fs.times.Store(100)
	if files, err := p.list(); !errors.Is(err, errListCutShort) {
		t.Errorf("a server that never finishes its list gave %d files and %v, want an error", len(files), err)
	}
}
