package main

import (
	"crypto/rand"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// First start: without a web password ReoMan asks for one on the web page
// (/setup), so nobody has to edit config.json.
//
// Whoever opens the page first must not simply get the cameras. Setting the
// password is therefore only allowed
//   - from this computer (browser on localhost), or
//   - with the one-time setup code that ReoMan prints in its window and in
//     server.log, e.g. for a Raspberry Pi without a screen.
//
// The loopback exception only counts for a request to "localhost"/127.0.0.1/
// [::1] from a page of ReoMan itself: a web page in the same browser can't post
// to it (Origin check), and a DNS name pointed at 127.0.0.1 doesn't count.

const setupCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O, 1/I

func newSetupCode() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	for i := range b {
		b[i] = setupCodeAlphabet[int(b[i])%len(setupCodeAlphabet)]
	}
	return string(b[:4]) + "-" + string(b[4:])
}

// normCode makes "abcd efgh" and "ABCD-EFGH" the same.
func normCode(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return -1
	}, s)
}

// fromThisComputer: a loopback client that asked for a loopback host name.
func fromThisComputer(r *http.Request) bool {
	addr, err := netip.ParseAddr(clientIP(r))
	if err != nil || !addr.Unmap().IsLoopback() {
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// sameOrigin: the form was sent by a page of ReoMan itself.
func sameOrigin(r *http.Request) bool {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return false
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

type setupInfo struct {
	Needed   bool `json:"needed"`    // no password yet
	NeedCode bool `json:"need_code"` // not from this computer
}

func (a *app) handleSetupInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, setupInfo{Needed: !a.auth.configured(), NeedCode: !fromThisComputer(r)})
}

func (a *app) handleSetupPage(static fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.auth.configured() {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFileFS(w, r, static, "setup.html")
	}
}

// startSetup: without a password, make a setup code and say where to go.
func (a *app) startSetup() {
	if a.auth.configured() {
		return
	}
	a.setupCode = newSetupCode()
	log.Printf("Erster Start: Passwort fuer die Webseite festlegen unter %s", localURL(a.cfg.Listen))
	log.Printf("Von einem anderen Geraet (http://<IP dieses Computers>:<Port>) braucht es dazu den Code %s", a.setupCode)
	// and as a box that stands out in the console window (or the systemd journal)
	line := strings.Repeat("=", 64)
	fmt.Printf("\n%s\n  ReoMan: erster Start / first start\n\n  Passwort festlegen / set password:  %s\n  Von einem anderen Geraet / from another device:\n    http://<IP dieses Computers>:%s  +  Code  %s\n%s\n\n",
		line, localURL(a.cfg.Listen), listenPort(a.cfg.Listen), a.setupCode, line)
}

func listenPort(listen string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil {
		return port
	}
	return "8080"
}

func (a *app) handleSetup(w http.ResponseWriter, r *http.Request) {
	fail := func(e string) { http.Redirect(w, r, "/setup?e="+e, http.StatusSeeOther) }
	if a.auth.configured() {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	ip := clientIP(r)
	if !fromThisComputer(r) {
		if a.auth.tooManyFailures(ip, false) {
			fail("wait")
			return
		}
		if normCode(r.PostFormValue("code")) != normCode(a.setupCode) {
			a.auth.tooManyFailures(ip, true)
			log.Printf("Einrichtung: falscher Code von %s", ip)
			fail("code")
			return
		}
	}
	pw := r.PostFormValue("password")
	switch {
	case len(pw) < 6:
		fail("short")
		return
	case pw != r.PostFormValue("password2"):
		fail("same")
		return
	}
	hash, err := hashPassword(pw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.setupMu.Lock()
	defer a.setupMu.Unlock()
	if a.auth.configured() { // someone else was faster
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := a.cfg.setPasswordHash(hash); err != nil {
		http.Error(w, "Speichern fehlgeschlagen: "+err.Error(), http.StatusInternalServerError)
		return
	}
	a.auth.setPassword(hash)
	log.Printf("Passwort der Webseite wurde eingerichtet (von %s)", ip)
	a.auth.startSession(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
