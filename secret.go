package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Device passwords are stored sealed in config.json:
//
//	"dpapi:..."  Windows: encrypted with the Windows user account (DPAPI). Only
//	             this user on this computer can decrypt it.
//	"dpapim:..." Windows, while ReoMan runs as a service: DPAPI bound to this
//	             computer, so the service account can decrypt it too.
//	"aes:..."    Mac/Linux: AES-256-GCM with a random key in reoman.key next to
//	             the config.
//
// This protects the file when it is copied or looked at. Anyone who can run
// programs as this user can of course still start ReoMan, which needs the
// passwords to connect.

const (
	prefixDPAPI  = "dpapi:"
	prefixDPAPIM = "dpapim:"
	prefixAES    = "aes:"
)

type secrets struct {
	keyFile string
	key     []byte // AES key, loaded on first use
	machine bool   // Windows: seal for this computer (service) instead of the user
}

func isSealed(s string) bool {
	return strings.HasPrefix(s, prefixDPAPI) || strings.HasPrefix(s, prefixDPAPIM) || strings.HasPrefix(s, prefixAES)
}

func (s *secrets) seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if dpapiAvailable {
		b, err := dpapiProtect([]byte(plain), s.machine)
		if err != nil {
			return "", err
		}
		if s.machine {
			return prefixDPAPIM + b64(b), nil
		}
		return prefixDPAPI + b64(b), nil
	}
	gcm, err := s.gcm(true)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return prefixAES + b64(gcm.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func (s *secrets) open(sealed string) (string, error) {
	switch {
	case strings.HasPrefix(sealed, prefixDPAPI), strings.HasPrefix(sealed, prefixDPAPIM):
		if !dpapiAvailable {
			return "", errors.New("mit Windows verschluesselt, hier nicht lesbar")
		}
		_, data, _ := strings.Cut(sealed, ":")
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return "", err
		}
		plain, err := dpapiUnprotect(b)
		if err != nil {
			return "", errors.New("gehoert zu einem anderen Windows-Benutzer oder Computer")
		}
		return string(plain), nil

	case strings.HasPrefix(sealed, prefixAES):
		b, err := base64.StdEncoding.DecodeString(sealed[len(prefixAES):])
		if err != nil {
			return "", err
		}
		gcm, err := s.gcm(false)
		if err != nil {
			return "", err
		}
		if len(b) < gcm.NonceSize() {
			return "", errors.New("beschaedigt")
		}
		plain, err := gcm.Open(nil, b[:gcm.NonceSize()], b[gcm.NonceSize():], nil)
		if err != nil {
			return "", errors.New("passt nicht zu reoman.key")
		}
		return string(plain), nil
	}
	return sealed, nil // not sealed (older config)
}

func (s *secrets) gcm(create bool) (cipher.AEAD, error) {
	if s.key == nil {
		key, err := os.ReadFile(s.keyFile)
		switch {
		case err == nil && len(key) == 32:
			s.key = key
		case create && errors.Is(err, os.ErrNotExist):
			key = make([]byte, 32)
			if _, err := rand.Read(key); err != nil {
				return nil, err
			}
			if err := os.WriteFile(s.keyFile, key, 0o600); err != nil {
				return nil, err
			}
			s.key = key
		default:
			return nil, errors.New("reoman.key fehlt oder ist beschaedigt")
		}
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// ---- web password: stored only as a salted PBKDF2 hash ---------------------

const pbkdf2Iter = 600_000

func hashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, pbkdf2Iter, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdf2Iter,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func checkPassword(hash, pw string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[2])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}
