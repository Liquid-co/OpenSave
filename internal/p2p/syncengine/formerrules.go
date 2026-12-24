package syncengine

import (
	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/ignore"
)

// What was agreed on before a game's exclusion rules changed.
//
// A merge base is a hash of the save as the rules of its time saw it. Under
// other rules neither side can match it again, and a base that matches neither
// reads as both having moved: a question about a save only one of them
// changed. It cannot be written anew when the rules change, for want of
// knowing what the other device holds by then, and what this one held when
// the two last met. So it stays as it is, and is read here: a side that still
// hashes to it under rules the game had before has not changed since, and its
// hash today says the same thing in today's terms.
//
// That also covers a sync that was running when the rules changed, and records
// a base in the former terms after it.

// inTodaysTerms is a merge base of a save location as today's rules see it, or
// the base as it is where neither side can be shown to be at it. local and
// remote are filtered by today's rules, and the other two are not filtered.
//
// A file the rules left out before and don't now was never agreed on. With
// another one on each side, neverAgreed is true and the base stays unmatched,
// so that the person is asked: taking the side that "changed" replaced a file
// this device had kept for itself until then. Nothing else may settle it. The
// record of a save says which one it was carried on from, and that one was
// taken over without the file.
func (e *Engine) inTodaysTerms(gameID, base string, local, remote, unfilteredLocal, unfilteredRemote delta.Manifest) (now string, neverAgreed bool) {
	localHash, remoteHash := local.RootHash(delta.PrimaryRoot), remote.RootHash(delta.PrimaryRoot)
	if base == "" || base == localHash || base == remoteHash {
		return base, false
	}
	// Before there were any rules, everything was hashed.
	wasLocal, wasRemote := unfilteredLocal, unfilteredRemote
	former := e.Store.FormerRules(gameID)
	for i := 0; ; i++ {
		localIs, remoteIs := wasLocal.RootHash(delta.PrimaryRoot) == base, wasRemote.RootHash(delta.PrimaryRoot) == base
		switch {
		case (localIs || remoteIs) && differInNew(local, remote, wasLocal, wasRemote):
			return base, true
		case localIs:
			return localHash, false
		case remoteIs:
			return remoteHash, false
		case i == len(former):
			return base, false
		}
		rules := ignore.Parse(former[i])
		wasLocal, wasRemote = filterManifest(unfilteredLocal, rules), filterManifest(unfilteredRemote, rules)
	}
}

// differInNew reports whether the two sides hold different versions of a file
// that neither of the former views had.
func differInNew(local, remote, formerLocal, formerRemote delta.Manifest) bool {
	for p, here := range local.Files {
		there, both := remote.Files[p]
		_, had := formerLocal.Files[p]
		_, theyHad := formerRemote.Files[p]
		if both && !had && !theyHad && here.Hash != there.Hash {
			return true
		}
	}
	return false
}
