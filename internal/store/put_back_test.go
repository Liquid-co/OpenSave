package store

import "testing"

// Which of the saves held is a later one than the one put back.
func TestPutBackAt(t *testing.T) {
	for _, tc := range []struct {
		name string
		held []string
		at   string
		late []string // held after it, so to be taken from the other device
		not  []string
	}{
		{"the last one held", []string{"one", "two"}, "two", nil, []string{"one", "two"}},
		{"one from before it", []string{"one", "two", "three"}, "two", []string{"three"}, []string{"one", "two", "never here"}},
		{"held twice", []string{"two", "one", "two"}, "two", nil, []string{"one"}},
		{"not known, so from before all", []string{"one", "two"}, "old", []string{"one", "two"}, []string{"old", "never here"}},
		{"nothing known", nil, "old", nil, []string{"old", "never here"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHeldFixture(t)
			if err := f.s.UpsertPeer(Peer{ID: "p", Name: "P"}); err != nil {
				t.Fatal(err)
			}
			f.hold(tc.held...)
			upTo, err := f.s.PuttingBack("g")
			if err != nil {
				t.Fatal(err)
			}
			if !f.s.WithheldPutBack("g", "p") {
				t.Error("given to the other device while it is being put in place")
			}
			f.hold(tc.at) // read once it is in place
			if err := f.s.PutBackAt("g", "", tc.at, upTo); err != nil {
				t.Fatal(err)
			}
			if got := f.s.WithheldPutBack("g", "p"); got != (len(tc.late) > 0) {
				t.Errorf("withheld from the other device: %v", got)
			}
			for _, hash := range tc.late {
				if at, after := f.s.HeldAfterPutBack("g", "p", "", hash); !after || at != tc.at {
					t.Errorf("%q does not read as held after %q", hash, tc.at)
				}
			}
			if _, after := f.s.HeldAfterPutBack("g", "p", "", tc.not...); after {
				t.Errorf("one of %q reads as held after %q", tc.not, tc.at)
			}
		})
	}
}
