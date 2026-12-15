package main

import "testing"

func TestLocalURL(t *testing.T) {
	for in, want := range map[string]string{
		":8080":          "http://localhost:8080",
		"0.0.0.0:42043":  "http://localhost:42043",
		"127.0.0.1:8095": "http://127.0.0.1:8095",
		"[::]:8080":      "http://localhost:8080",
		"kaputt":         "http://localhost:8080",
	} {
		if got := localURL(in); got != want {
			t.Errorf("localURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInAppBundle(t *testing.T) {
	// only true on macOS; the path test itself is the same everywhere
	if inAppBundle("/Users/x/reoman") {
		t.Error("plain program taken for an app bundle")
	}
}
