package cliapp

import "testing"

// The commands printed for getting a file back must paste as they are, in
// PowerShell and in sh: a name with a space quoted, and a ! pattern in single
// quotes, which sh does not expand.
func TestShellArg(t *testing.T) {
	for in, want := range map[string]string{
		"settings.ini":                    "settings.ini",
		"profile/user.cfg":                "profile/user.cfg",
		".opensave-locations/cfg/gpu.ini": ".opensave-locations/cfg/gpu.ini",
		"My Save.sav":                     "'My Save.sav'",
		"!settings.ini":                   "'!settings.ini'",
		"Jack's save.sav":                 `"Jack's save.sav"`,
		"":                                "''",
	} {
		if got := shellArg(in); got != want {
			t.Errorf("shellArg(%q) = %s, want %s", in, got, want)
		}
	}
}
