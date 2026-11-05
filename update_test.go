package main

import "testing"

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v0.1.1", "0.1.0", true},
		{"0.2.0", "0.1.9", true},
		{"0.1.10", "0.1.9", true},
		{"v0.1.0", "0.1.0", false},
		{"0.0.9", "0.1.0", false},
		{"v0.2.0", "dev", false},
		{"v0.2.0-beta", "0.1.0", false},
	} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestFromGitHub(t *testing.T) {
	ok := []string{
		"https://github.com/pgadient/ReoMan/releases/download/v0.1.1/x",
		"https://api.github.com/repos/pgadient/ReoMan/releases/latest",
		"https://release-assets.githubusercontent.com/abc",
	}
	bad := []string{
		"http://github.com/x",
		"https://github.com.evil.example/x",
		"https://evilgithub.com/x",
		"https://githubusercontent.com.evil.example/x",
		"file:///C:/x",
	}
	for _, u := range ok {
		if !fromGitHub(u) {
			t.Errorf("rejected %s", u)
		}
	}
	for _, u := range bad {
		if fromGitHub(u) {
			t.Errorf("accepted %s", u)
		}
	}
}
