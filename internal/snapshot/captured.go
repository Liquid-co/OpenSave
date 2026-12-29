package snapshot

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/opensave/opensave/internal/store"
)

// ArchivedFiles reads a snapshot's archive and lists the files it holds with
// their content hashes, as taking the snapshot here would have recorded them
// (store.RecordSnapshotFiles). For an archive made on another device, which
// arrives without that list.
func ArchivedFiles(zipPath string) ([]store.CapturedFile, error) {
	archive, done, err := OpenArchive(zipPath)
	if err != nil {
		return nil, err
	}
	defer done()
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var out []store.CapturedFile
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		hash, err := entryHash(f)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f.Name, err)
		}
		root, _ := rootOfEntry(f.Name)
		out = append(out, store.CapturedFile{Root: root, Path: ArchiveEntryRelPath(f.Name), Hash: hash})
	}
	return out, nil
}

func entryHash(f *zip.File) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
