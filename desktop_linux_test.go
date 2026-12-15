package main

import "testing"

func TestDesktopExec(t *testing.T) {
	for in, want := range map[string]string{
		"/opt/reoman/reoman":    `"/opt/reoman/reoman"`,
		"/home/a b/reoman":      `"/home/a b/reoman"`,
		`/x/"q"/$HOME/100%/r`:   `"/x/\\"q\\"/\\$HOME/100%%/r"`,
		"/x/back\\slash/reoman": `"/x/back\\\\slash/reoman"`,
	} {
		if got := desktopExec(in); got != want {
			t.Errorf("desktopExec(%q) = %s, want %s", in, got, want)
		}
	}
}
