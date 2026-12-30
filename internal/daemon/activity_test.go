package daemon

import "testing"

// A device's own brackets are part of its name; those after it are what the
// snapshot was called over there.
func TestMirrorDevice(t *testing.T) {
	for comment, want := range map[string]string{
		"Synced from peer: Deck":                                               "Deck",
		"Synced from peer: Deck (Auto backup)":                                 "Deck",
		"Synced from peer: Deck (docked) (Auto backup)":                        "Deck (docked)",
		"Synced from peer: Deck (docked) (boss (hard mode))":                   "Deck (docked)",
		"Synced from peer: Deck (docked) (Synced from peer: PC (Auto backup))": "Deck (docked)",
		"Synced from peer: Deck (at last :))":                                  "Deck",
		"Synced from peer: Deck (lost :()":                                     "Deck",
		"Synced from peer: (home) (Auto backup)":                               "(home)",
		"Auto backup":                                                          "",
	} {
		if got, ok := mirrorDevice(comment); got != want || ok != (want != "") {
			t.Errorf("%q came from %q (%v), want %q", comment, got, ok, want)
		}
	}
}
