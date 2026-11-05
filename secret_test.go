package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPasswordHash(t *testing.T) {
	h, err := hashPassword("geheim123")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h, "geheim123") {
		t.Fatal("hash contains the password")
	}
	if !checkPassword(h, "geheim123") {
		t.Fatal("right password rejected")
	}
	if checkPassword(h, "geheim124") || checkPassword(h, "") || checkPassword("x", "geheim123") {
		t.Fatal("wrong password accepted")
	}
}

func TestSealRoundTrip(t *testing.T) {
	s := &secrets{keyFile: filepath.Join(t.TempDir(), "reoman.key")}
	sealed, err := s.seal("NVR-Pa$$wort")
	if err != nil {
		t.Fatal(err)
	}
	if !isSealed(sealed) || strings.Contains(sealed, "NVR-Pa$$wort") {
		t.Fatalf("not sealed: %q", sealed)
	}
	plain, err := s.open(sealed)
	if err != nil || plain != "NVR-Pa$$wort" {
		t.Fatalf("open: %q %v", plain, err)
	}
	// tampered data must not decrypt
	if _, err := s.open(sealed[:len(sealed)-4] + "AAAA"); err == nil {
		t.Fatal("tampered secret decrypted")
	}
}

// The AES variant is what Mac and Linux use; test it on every platform.
func TestSealAES(t *testing.T) {
	s := &secrets{keyFile: filepath.Join(t.TempDir(), "reoman.key")}
	gcm, err := s.gcm(true)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	sealed := prefixAES + b64(gcm.Seal(nonce, nonce, []byte("abc"), nil))
	if plain, err := s.open(sealed); err != nil || plain != "abc" {
		t.Fatalf("open: %q %v", plain, err)
	}
	other := &secrets{keyFile: filepath.Join(t.TempDir(), "reoman.key")}
	if _, err := other.gcm(true); err != nil {
		t.Fatal(err)
	}
	if _, err := other.open(sealed); err == nil {
		t.Fatal("decrypted with a different key")
	}
}
