package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	cookieName  = "reoman"
	sessionLife = 30 * 24 * time.Hour
)

// auth uses signed cookies: "<expiry>.<hmac>". The signing key is derived from
// a random secret stored in session.key and the password hash, so changing the
// password logs everybody out.
type auth struct {
	passwordHash string
	key          []byte

	mu       sync.Mutex
	failures map[string][]time.Time
}

func newAuth(passwordHash, keyFile string) *auth {
	secret, err := os.ReadFile(keyFile)
	if err != nil || len(secret) < 32 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(keyFile, secret, 0o600); err != nil {
			log.Printf("session.key konnte nicht gespeichert werden (Login gilt nur bis zum Neustart): %v", err)
		}
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(passwordHash))
	return &auth{passwordHash: passwordHash, key: mac.Sum(nil), failures: map[string][]time.Time{}}
}

func (a *auth) sign(exp int64) string {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *auth) valid(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	expStr, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(a.sign(exp)))
}

func (a *auth) require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.valid(r) {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		http.Error(w, "nicht angemeldet", http.StatusUnauthorized)
	})
}

// tooManyFailures allows 5 wrong passwords per 10 minutes and client.
func (a *auth) tooManyFailures(ip string, add bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	cutoff := time.Now().Add(-10 * time.Minute)
	recent := a.failures[ip][:0]
	for _, t := range a.failures[ip] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	if add {
		recent = append(recent, time.Now())
	}
	a.failures[ip] = recent
	return len(recent) >= 5
}

func (a *auth) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if a.tooManyFailures(ip, false) {
		http.Redirect(w, r, "/login?e=wait", http.StatusSeeOther)
		return
	}
	pw := r.PostFormValue("password")
	if !checkPassword(a.passwordHash, pw) {
		a.tooManyFailures(ip, true)
		log.Printf("falsches Passwort von %s", ip)
		time.Sleep(time.Second)
		http.Redirect(w, r, "/login?e=1", http.StatusSeeOther)
		return
	}

	exp := time.Now().Add(sessionLife).Unix()
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    strconv.FormatInt(exp, 10) + "." + a.sign(exp),
		Path:     "/",
		Expires:  time.Unix(exp, 0),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *auth) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// cgnat covers Tailscale addresses (100.64.0.0/10).
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// lanOnly rejects clients that are not on a private network (LAN or VPN), as a
// safety net in case the port is ever forwarded to the internet by mistake.
func lanOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr, err := netip.ParseAddr(clientIP(r))
		if err == nil {
			addr = addr.Unmap()
		}
		if err != nil || !(addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || cgnat.Contains(addr)) {
			http.Error(w, "nur im Heimnetz erlaubt", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; media-src 'self' blob:; img-src 'self' data:; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
