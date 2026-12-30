package store

import "testing"

// When a game came to its branch decides which device is followed. What is
// recorded about another branch than the one it is on says only that it came to
// this one later: a version without the table switched since.
func TestBranchSince(t *testing.T) {
	f := newHeldFixture(t)
	is := func(when, branch string, want int64) {
		t.Helper()
		if got := f.s.BranchSince("g", branch); got != want {
			t.Errorf("%s: %q since %d, want %d", when, branch, got, want)
		}
	}
	is("never switched", "main", 0)
	is("switched before it was recorded", "speedrun", 1)
	if err := f.s.UpsertPeer(Peer{ID: "p", Name: "P"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetPeerNote("g", "p", NoteLeftBranch, "speedrun"); err != nil {
		t.Fatal(err)
	}
	is("switched here by hand, not followed yet", "main", 2)

	for _, at := range []int64{500, 400} { // taken over from a device whose clock is behind
		if err := f.s.SetBranchSince("g", "speedrun", at); err != nil {
			t.Fatal(err)
		}
		is("recorded", "speedrun", at)
		is("switched since without a record", "main", at+1)
	}

	if err := f.s.SetBranchSince("untracked", "main", 900); err != nil {
		t.Fatal(err)
	}
	if got := f.s.BranchSince("untracked", "main"); got != 0 {
		t.Errorf("recorded for a game that is not tracked: %d", got)
	}
}
