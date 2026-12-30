package delta

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// markDeletePending puts path in the state a file is in when it is deleted
// while another program still has it open: deleted, still listed, refused to
// anyone opening it, until the returned function lets go of the last handle.
func markDeletePending(t *testing.T, path string) (letGo func()) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.DELETE|windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	// FILE_DISPOSITION_INFO without POSIX semantics: the classic delete, which
	// leaves the name in place while a handle is open.
	deleteFile := uint8(1)
	if err := windows.SetFileInformationByHandle(h, windows.FileDispositionInfo,
		(*byte)(unsafe.Pointer(&deleteFile)), uint32(unsafe.Sizeof(deleteFile))); err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	// Confirm the state, so the test cannot pass vacuously.
	if f, openErr := os.Open(path); openErr == nil {
		f.Close()
		windows.CloseHandle(h)
		t.Skip("a deleted file still open elsewhere could be opened here; nothing to test")
	} else if !os.IsPermission(openErr) {
		windows.CloseHandle(h)
		t.Skipf("opening a delete-pending file gave %v, not access denied; nothing to test", openErr)
	}
	closed := false
	return func() {
		if !closed {
			closed = true
			windows.CloseHandle(h)
		}
	}
}

// The real thing, not a stand-in error: a save another program still holds
// when it is deleted is refused, then gone once that program lets go — here on
// the first refusal — and is read as gone, not as unreadable.
func TestReadUnlessLeaving_AFileWindowsIsStillDeleting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "slot.sav")
	if err := os.WriteFile(path, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	letGo := markDeletePending(t, path)
	defer letGo()

	ClearHashCache()
	tries := 0
	_, err = readUnlessLeaving(func() (FileEntry, error) {
		tries++
		entry, err := cachedHashFile(path, info)
		if tries == 1 {
			if !os.IsPermission(err) {
				t.Fatalf("a file being deleted read as %v, not refused", err)
			}
			letGo()
		}
		return entry, err
	})
	if !os.IsNotExist(err) {
		t.Fatalf("after %d reads: %v, want it gone", tries, err)
	}
}

// Held past the retries, it is a file that exists and cannot be read, and the
// build still refuses rather than leave it out.
func TestBuildManifest_AFileStuckBeingDeletedStillFailsTheBuild(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.sav"), []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stuck.sav"), []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	letGo := markDeletePending(t, filepath.Join(dir, "stuck.sav"))
	defer letGo()

	ClearHashCache()
	if _, err := BuildManifest(dir); err == nil || !strings.Contains(strings.ToLower(err.Error()), "denied") {
		t.Fatalf("BuildManifest = %v, want the access-denied error", err)
	}
}
