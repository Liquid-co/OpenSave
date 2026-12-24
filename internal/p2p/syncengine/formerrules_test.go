package syncengine

import (
	"testing"

	"github.com/opensave/opensave/internal/delta"
	"github.com/opensave/opensave/internal/ignore"
)

func saveOf(files map[string]string) delta.Manifest {
	m := delta.Manifest{Files: map[string]delta.FileEntry{}}
	for p, hash := range files {
		m.Files[p] = delta.FileEntry{Hash: hash}
	}
	return m
}

// What was agreed on under an earlier list of excluded files, or the one
// before that, is still recognised on the side that has not changed since.
func TestInTodaysTerms(t *testing.T) {
	env := setupEngine(t)
	for _, rules := range []string{"*.log", "*.log\n*.tmp"} {
		if err := env.store.NoteFormerRules("game1", rules); err != nil {
			t.Fatal(err)
		}
	}
	agreed := map[string]string{"save": "1", "a.log": "l", "b.tmp": "t", "pc.cfg": "c"}
	with := func(p, hash string) map[string]string {
		m := map[string]string{p: hash}
		for q, h := range agreed {
			if _, has := m[q]; !has {
				m[q] = h
			}
		}
		return m
	}
	seen := func(files map[string]string, rules string) delta.Manifest {
		return filterManifest(saveOf(files), ignore.Parse(rules))
	}
	const today = "*.cfg"
	for name, c := range map[string]struct {
		local, remote map[string]string
		under         string // the rules it was agreed on under
		want          string // the side it is now: local, remote, or none
		ask           bool
	}{
		"played here, under the last list":           {with("save", "2"), agreed, "*.log\n*.tmp", "remote", false},
		"played there, under the last list":          {agreed, with("save", "2"), "*.log\n*.tmp", "local", false},
		"played here, under the list before that":    {with("save", "2"), agreed, "*.log", "remote", false},
		"played here, with no list":                  {with("save", "2"), agreed, "", "remote", false},
		"played on both":                             {with("save", "2"), with("save", "3"), "*.log", "none", false},
		"another version of a file that syncs again": {agreed, with("a.log", "m"), "*.log", "none", true},
	} {
		t.Run(name, func(t *testing.T) {
			local, remote := seen(c.local, today), seen(c.remote, today)
			base := seen(agreed, c.under).ManifestHash()
			now, neverAgreed := env.engine.inTodaysTerms("game1", base, local, remote, saveOf(c.local), saveOf(c.remote))
			want := map[string]string{"local": local.ManifestHash(), "remote": remote.ManifestHash(), "none": base}[c.want]
			if now != want || neverAgreed != c.ask {
				t.Errorf("the base is %.8s, never agreed: %v; want the %s one (%.8s), %v", now, neverAgreed, c.want, want, c.ask)
			}
		})
	}
}
