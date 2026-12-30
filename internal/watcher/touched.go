package watcher

import (
	"path/filepath"
	"strings"

	"github.com/opensave/opensave/internal/delta"
)

// maxTouched bounds the names kept for one burst. Past it — a save copied in,
// or restored — reading the whole save again costs little more than reading
// those files.
const maxTouched = 20000

// touch records a path the filesystem said changed. Event loop only.
func (gw *gameWatch) touch(path string) {
	if gw.touchedAll {
		return
	}
	if len(gw.touched) >= maxTouched {
		gw.touchedAll, gw.touched = true, nil
		return
	}
	if gw.touched == nil {
		gw.touched = map[string]struct{}{}
	}
	gw.touched[path] = struct{}{}
}

// noteRegistered records a folder that has just come under watch.
func (gw *gameWatch) noteRegistered(dir string) {
	gw.registeredMu.Lock()
	defer gw.registeredMu.Unlock()
	gw.registered = append(gw.registered, dir)
}

// touchRegistered counts the folders registered since the last rescan as
// changed, with all they hold. Event loop only.
func (gw *gameWatch) touchRegistered() {
	gw.registeredMu.Lock()
	dirs := gw.registered
	gw.registered = nil
	gw.registeredMu.Unlock()
	if len(dirs) == 0 {
		gw.touchedAll = true // asked to look again without being told where
		return
	}
	for _, dir := range dirs {
		gw.touch(dir)
	}
}

// dropTouched forgets the cached hashes of what the burst changed, and starts
// the next burst's list. Event loop only.
func (gw *gameWatch) dropTouched() {
	touched, all := gw.touched, gw.touchedAll
	gw.touched, gw.touchedAll = nil, false

	roots := append([]string{gw.savePath}, mapValues(gw.extra)...)
	if !all && !gw.isFile {
		byRoot := map[string][]string{}
		for path := range touched {
			root, ok := gw.locationOf(path, roots)
			if !ok {
				all = true
				break
			}
			byRoot[root] = append(byRoot[root], path)
		}
		if !all {
			for root, paths := range byRoot {
				delta.InvalidateFiles(root, paths)
			}
			return
		}
	}
	for _, root := range roots {
		delta.InvalidateRoot(root)
	}
}

// locationOf is the save location an event's path belongs to.
func (gw *gameWatch) locationOf(path string, roots []string) (string, bool) {
	key := watchKey(gw.asWritten(filepath.Clean(path)))
	for _, root := range roots {
		r := watchKey(root)
		if key == r || strings.HasPrefix(key, strings.TrimSuffix(r, string(filepath.Separator))+string(filepath.Separator)) {
			return root, true
		}
	}
	return "", false
}
