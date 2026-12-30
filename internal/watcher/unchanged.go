package watcher

import "github.com/opensave/opensave/internal/delta"

// unchanged reports whether the save is as it was last recorded, for a look no
// event prompted (catchUpOne). handleChange opens every file first, to wait for
// a game still writing, which for a large save costs more than reading it from
// the cache; a save that is as it was needs no waiting for. Only "yes" is an
// answer: anything else goes the ordinary way.
func (e *Engine) unchanged(gw *gameWatch) bool {
	last, err := e.cb.GetLastManifestHash(gw.gameID)
	if err != nil || last == "" {
		return false
	}
	m, failures, err := delta.BuildMultiManifest(gw.savePath, gw.extra)
	if err != nil || len(failures) > 0 {
		return false
	}
	ignoreText := ""
	if e.cb.IgnoreRules != nil {
		ignoreText = e.cb.IgnoreRules(gw.gameID)
	}
	return ContentHash(m, ignoreText) == last
}
