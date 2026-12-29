package store

import (
	"fmt"
	"slices"
	"testing"
)

func TestFormerRules(t *testing.T) {
	f := newHeldFixture(t)
	want := func(when string, rules ...string) {
		t.Helper()
		if got := f.s.FormerRules("g"); !slices.Equal(got, rules) {
			t.Errorf("%s: %q, want %q", when, got, rules)
		}
	}
	note := func(rules string) {
		t.Helper()
		if err := f.s.NoteFormerRules("g", rules); err != nil {
			t.Fatal(err)
		}
	}
	want("at first")
	note("")
	note("*.log")
	note("")
	want("the latest first, each once", "", "*.log")
	for i := range formerRulesKept {
		note(fmt.Sprint(i))
	}
	want("only the last few", "4", "3", "2", "1", "0")
	if err := f.s.ForgetGameSyncState("g"); err != nil {
		t.Fatal(err)
	}
	want("untracked")
	if err := f.s.NoteFormerRules("not tracked", "*.log"); err != nil || len(f.s.FormerRules("not tracked")) != 0 {
		t.Errorf("a game that isn't tracked: %v, %q", err, f.s.FormerRules("not tracked"))
	}
}
