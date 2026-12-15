package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFromThisComputer(t *testing.T) {
	for _, c := range []struct {
		remote, host string
		want         bool
	}{
		{"127.0.0.1:5000", "localhost:8080", true},
		{"127.0.0.1:5000", "127.0.0.1:8080", true},
		{"[::1]:5000", "[::1]:8080", true},
		{"127.0.0.1:5000", "evil.example:8080", false}, // DNS rebinding
		{"192.168.1.5:5000", "localhost:8080", false},
		{"192.168.1.5:5000", "192.168.1.2:8080", false},
	} {
		r := httptest.NewRequest("POST", "/setup", nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		if got := fromThisComputer(r); got != c.want {
			t.Errorf("%s -> %s: %v, want %v", c.remote, c.host, got, c.want)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	r := httptest.NewRequest("POST", "/setup", nil)
	r.Host = "localhost:8080"
	if sameOrigin(r) {
		t.Error("no Origin accepted")
	}
	r.Header.Set("Origin", "http://localhost:8080")
	if !sameOrigin(r) {
		t.Error("own Origin refused")
	}
	r.Header.Set("Origin", "https://evil.example")
	if sameOrigin(r) {
		t.Error("foreign Origin accepted")
	}
	r.Header.Set("Origin", "http://localhost:8080")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if sameOrigin(r) {
		t.Error("cross-site accepted")
	}
}

func TestSetupCode(t *testing.T) {
	c := newSetupCode()
	if len(c) != 9 || c[4] != '-' || normCode(strings.ToLower(c)) != normCode(c) || normCode("ab cd-ef gh") != "ABCDEFGH" {
		t.Errorf("code %q", c)
	}
}

// The whole first start: no password, the page sets one, after that /setup is closed.
func TestSetupFlow(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadConfig(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: cfg, auth: newAuth(cfg.PasswordHash, filepath.Join(dir, "session.key"))}
	a.startSetup()
	if a.auth.configured() || a.setupCode == "" {
		t.Fatal("not in setup mode")
	}
	post := func(remote string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/setup", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr, r.Host = remote, "192.168.1.2:8080"
		r.Header.Set("Origin", "http://192.168.1.2:8080")
		w := httptest.NewRecorder()
		a.handleSetup(w, r)
		return w
	}
	pw := url.Values{"password": {"geheim123"}, "password2": {"geheim123"}}

	// from the LAN without the code: refused
	if w := post("192.168.1.5:4000", pw); !strings.Contains(w.Header().Get("Location"), "e=code") || a.auth.configured() {
		t.Fatalf("without code: %d %s", w.Code, w.Header().Get("Location"))
	}
	// passwords differ
	bad := url.Values{"password": {"geheim123"}, "password2": {"geheim124"}, "code": {a.setupCode}}
	if w := post("192.168.1.5:4000", bad); !strings.Contains(w.Header().Get("Location"), "e=same") {
		t.Fatalf("different passwords: %s", w.Header().Get("Location"))
	}
	// with the code
	pw.Set("code", strings.ToLower(a.setupCode))
	w := post("192.168.1.5:4000", pw)
	if w.Header().Get("Location") != "/" || !a.auth.configured() {
		t.Fatalf("with code: %d %s", w.Code, w.Header().Get("Location"))
	}
	if len(w.Result().Cookies()) == 0 {
		t.Error("not signed in after setup")
	}
	// saved as a hash, not in plain text
	data, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if strings.Contains(string(data), "geheim123") || !strings.Contains(string(data), "password_hash") {
		t.Errorf("config.json: %s", data)
	}
	// once set, /setup can't change it
	pw.Set("password", "anderes99")
	pw.Set("password2", "anderes99")
	post("192.168.1.5:4000", pw)
	cfg2, err := loadConfig(filepath.Join(dir, "config.json"))
	if err != nil || !checkPassword(cfg2.PasswordHash, "geheim123") {
		t.Error("password changed after setup")
	}
	// login page and / lead to login now
	r := httptest.NewRequest("GET", "/", nil)
	w = httptest.NewRecorder()
	a.auth.require(http.NotFoundHandler()).ServeHTTP(w, r)
	if w.Header().Get("Location") != "/login" {
		t.Errorf("/ -> %s", w.Header().Get("Location"))
	}
}
