//go:build windows

package daemon

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// Nothing is decided about a save with a file open: no new question is asked,
// and one already asked is not taken back, to be put again when it is closed.
func TestCloudWaitsForAnOpenSaveFile(t *testing.T) {
	for name, asked := range map[string]bool{"nothing asked yet": false, "already asked": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			desktop := newCloudDevice(t, "Desktop", dir)
			deck := newCloudDevice(t, "Steam Deck", dir)
			deck.play("deck's own start")
			desktop.play("act 1")
			want := 0
			if asked {
				if want = len(deck.check()); want != 1 {
					t.Fatalf("setup: %d questions, want one", want)
				}
			}
			told := 0
			deck.d.OnCloudOffers = func([]CloudOffer) { told++ }

			path, err := windows.UTF16PtrFromString(filepath.Join(deck.save, "user1.dat"))
			if err != nil {
				t.Fatal(err)
			}
			open, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			offers := deck.check()
			windows.CloseHandle(open)
			if len(offers) != want || told != 0 {
				t.Errorf("%d question(s) open and %d notice(s) with a file open, want %d and none", len(offers), told, want)
			}
			if offers := deck.check(); len(offers) != 1 {
				t.Errorf("%d question(s) after it was closed, want one", len(offers))
			}
		})
	}
}
