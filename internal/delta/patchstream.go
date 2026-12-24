package delta

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/opensave/opensave/internal/fsx"
)

// PatchWriter reconstructs a file incrementally, so a sync never has to hold
// a whole file in memory. PatchFile's original shape took every fetched block
// as one []BlockSource, which meant pulling a 1 GB save allocated a 1 GB
// slice before a single byte reached disk — fine for a 200 KB save file,
// fatal on a Deck syncing a large one.
//
// Blocks land at their own offset via WriteAt, so they may arrive in any
// order and from any number of goroutines at once. That is what lets the
// fetcher pipeline requests instead of collecting them.
//
// Nothing of the save is touched, no folder of it made either, until Place:
// a sync rebuilds every file of a save this way first, and puts them in place
// together.
type PatchWriter struct {
	filePath  string
	tmpPath   string
	out       *os.File
	entry     FileEntry
	blockSize int64
	// size is the length the rebuilt file must end up at, summed from the
	// block list rather than taken from FileEntry.Size. The blocks are the
	// authority on content, callers legitimately build an entry without
	// setting Size, and a Size that disagreed with them would silently
	// truncate the result.
	size int64

	mu       sync.Mutex
	written  map[int]bool
	firstErr error
	closed   bool
	placed   bool
}

// rebuilding is the temp files being written now or waiting to be put in
// place. The manifest walk clears old ones away, and a large save over a slow
// connection is older than that before the last of its files is here.
var rebuilding sync.Map

// tempFor is where a file is rebuilt: beside it, or while its folder is not
// there, in the nearest one that is.
func tempFor(filePath string) string {
	dir := filepath.Dir(filePath)
	for in := dir; in != filepath.Dir(in); in = filepath.Dir(in) {
		if _, err := os.Stat(in); err != nil {
			continue
		}
		if in == dir {
			break
		}
		return filepath.Join(in, fmt.Sprintf(".%x", sha256.Sum256([]byte(filePath)))[:17]+TmpSuffix)
	}
	return filePath + TmpSuffix
}

// NewPatchWriter opens the temp file that filePath will be rebuilt into and
// sizes it up front, so out-of-order blocks can be written at their offsets.
func NewPatchWriter(filePath string, remoteEntry FileEntry) (*PatchWriter, error) {
	blockSize := int64(remoteEntry.BlockSize)
	if blockSize <= 0 {
		blockSize = defaultBlockSize
	}

	size := sizeOfBlocks(remoteEntry)
	tmpPath := tempFor(filePath)
	rebuilding.Store(tmpPath, true) // written over what an earlier one left (Leave)
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o666)
	if err != nil {
		rebuilding.Delete(tmpPath)
		return nil, fmt.Errorf("create temp file: %w", err)
	}
	if err := out.Truncate(size); err != nil {
		out.Close()
		removeWithRetry(tmpPath)
		rebuilding.Delete(tmpPath)
		return nil, fmt.Errorf("size temp file: %w", err)
	}

	return &PatchWriter{
		filePath:  filePath,
		tmpPath:   tmpPath,
		out:       out,
		entry:     remoteEntry,
		blockSize: blockSize,
		size:      size,
		written:   make(map[int]bool, len(remoteEntry.Blocks)),
	}, nil
}

func sizeOfBlocks(entry FileEntry) (size int64) {
	for _, b := range entry.Blocks {
		size += int64(b.Length)
	}
	return size
}

// Rebuilt is a file with these contents that an earlier attempt finished and
// left (Leave), ready for Place, or nil: a large save over a bad connection
// need not start over every time it breaks off.
func Rebuilt(filePath string, entry FileEntry) *PatchWriter {
	tmpPath := tempFor(filePath)
	info, err := os.Stat(tmpPath)
	if err != nil || info.Size() != sizeOfBlocks(entry) {
		return nil
	}
	if _, live := rebuilding.LoadOrStore(tmpPath, true); live {
		return nil
	}
	if hash, err := hashFileWhole(tmpPath); err != nil || hash != entry.Hash {
		rebuilding.Delete(tmpPath)
		return nil
	}
	return &PatchWriter{filePath: filePath, tmpPath: tmpPath, entry: entry, closed: true}
}

// Leave leaves a finished file that was not put in place for the next attempt
// (Rebuilt). The manifest walk clears it away if there is none for a while.
//
// It returns what is left, "" if nothing is, for RemoveLeft.
func (w *PatchWriter) Leave() string {
	if _, live := rebuilding.LoadAndDelete(w.tmpPath); !live || w.placed {
		return ""
	}
	return w.tmpPath
}

// RemoveLeft removes a file that Leave left and nobody has come back for.
func RemoveLeft(tmpPath string) {
	if _, live := rebuilding.Load(tmpPath); !live {
		_ = os.Remove(tmpPath)
	}
}

// ClearLeft removes what is left in a folder that is itself to be removed,
// which a folder holding a file cannot be.
func ClearLeft(dir string) {
	left, _ := filepath.Glob(filepath.Join(dir, "*"+TmpSuffix))
	for _, p := range left {
		RemoveLeft(p)
	}
}

// SeedUnchanged copies every block that isn't being fetched from the existing
// local file, which is what makes this a delta transfer rather than a full
// re-download. Blocks the peer is sending are skipped — WriteBlock fills them.
func (w *PatchWriter) SeedUnchanged(srcPath string, incoming map[int]bool) error {
	missing := make([]Block, 0, len(w.entry.Blocks))
	for _, block := range w.entry.Blocks {
		if !incoming[block.Index] {
			missing = append(missing, block)
		}
	}
	if len(missing) == 0 {
		return nil
	}

	src, err := fsx.OpenShared(srcPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%d block(s) were not sent by the peer and there is no local file to copy them from", len(missing))
		}
		return fmt.Errorf("open source file for unchanged blocks: %w", err)
	}
	defer src.Close()

	// One reusable buffer: these blocks are copied one at a time, so there is
	// no reason to allocate per block.
	buf := make([]byte, w.blockSize)
	for _, block := range missing {
		offset := int64(block.Index) * w.blockSize
		n := block.Length
		if int64(n) > w.blockSize {
			n = int(w.blockSize)
		}
		if _, err := src.ReadAt(buf[:n], offset); err != nil && err != io.EOF {
			return fmt.Errorf("read unchanged block %d from local file: %w", block.Index, err)
		}
		if err := w.WriteBlock(block.Index, buf[:n]); err != nil {
			return err
		}
	}
	return nil
}

// WriteBlock places one block's bytes at its offset. Safe to call
// concurrently: the writes target disjoint ranges of the same file.
func (w *PatchWriter) WriteBlock(index int, data []byte) error {
	offset := int64(index) * w.blockSize
	if end := offset + int64(len(data)); end > w.size {
		return w.fail(fmt.Errorf("block %d runs past the expected file size (%d > %d) — the peer's file changed mid-transfer",
			index, end, w.size))
	}
	if _, err := w.out.WriteAt(data, offset); err != nil {
		return w.fail(fmt.Errorf("write block %d: %w", index, err))
	}

	w.mu.Lock()
	w.written[index] = true
	w.mu.Unlock()
	return nil
}

func (w *PatchWriter) fail(err error) error {
	w.mu.Lock()
	if w.firstErr == nil {
		w.firstErr = err
	}
	w.mu.Unlock()
	return err
}

// Commit is Finish and Place in one.
func (w *PatchWriter) Commit() error {
	if err := w.Finish(); err != nil {
		return err
	}
	return w.Place()
}

// Finish verifies the rebuilt file against the manifest's whole-file hash and
// leaves it ready to be put in place. The existing save is not touched.
func (w *PatchWriter) Finish() error {
	w.mu.Lock()
	if w.firstErr != nil {
		err := w.firstErr
		w.mu.Unlock()
		w.Abort()
		return err
	}
	// Count against the manifest rather than comparing lengths: a peer that
	// sends an index the manifest doesn't list must not mask a real gap.
	missing := 0
	for _, b := range w.entry.Blocks {
		if !w.written[b.Index] {
			missing++
		}
	}
	w.mu.Unlock()

	if missing > 0 {
		w.Abort()
		return fmt.Errorf("patch incomplete for %s: %d of %d blocks never arrived",
			w.filePath, missing, len(w.entry.Blocks))
	}

	if err := w.out.Sync(); err != nil {
		w.Abort()
		return fmt.Errorf("flush patched file: %w", err)
	}
	if err := w.close(); err != nil {
		w.Abort()
		return fmt.Errorf("close patched file: %w", err)
	}

	gotHash, err := hashFileWhole(w.tmpPath)
	if err != nil {
		w.Abort()
		return fmt.Errorf("hash reconstructed file: %w", err)
	}
	if gotHash != w.entry.Hash {
		w.Abort()
		return fmt.Errorf("patch integrity check failed for %s: expected %s got %s",
			w.filePath, w.entry.Hash, gotHash)
	}
	return nil
}

// Place atomically replaces the original with the file Finish left ready.
func (w *PatchWriter) Place() error {
	if err := os.MkdirAll(filepath.Dir(w.filePath), 0o777); err != nil {
		w.Abort()
		return fmt.Errorf("create parent dir: %w", err)
	}
	clearReadOnlyIfSet(w.tmpPath)
	if err := replaceWithRetry(w.tmpPath, w.filePath); err != nil {
		w.Abort()
		return fmt.Errorf("finalize patched file: %w", err)
	}
	w.placed = true
	rebuilding.Delete(w.tmpPath)
	return nil
}

// Abort discards the reconstruction, unless it is in place already. Safe to
// call more than once, and safe to defer alongside Commit.
func (w *PatchWriter) Abort() {
	if w.placed {
		return
	}
	_ = w.close()
	removeWithRetry(w.tmpPath)
	rebuilding.Delete(w.tmpPath)
}

func (w *PatchWriter) close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	w.mu.Unlock()
	return w.out.Close()
}
