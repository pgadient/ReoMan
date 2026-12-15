package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Self-update from GitHub releases, like TikMan and AirMan.
//
// The newest release of pgadient/ReoMan must contain the program for this
// platform, named exactly "ReoMan-<version>-<variant>" (see releaseVariant).
// It is only taken from GitHub over HTTPS (also after redirects), must match
// the SHA-256 checksum GitHub lists for it and must be a complete program for
// this operating system. The running program is then swapped in place, under
// the same file name, and restarted.
//
// macOS only reports a new version: the program there is unsigned, and
// replacing it behind Gatekeeper's back is left to the user (as in TikMan).

// version is set by the build scripts (-ldflags "-X main.version=0.1.0").
var version = "dev"

const (
	updateRepo   = "pgadient/ReoMan"
	updateMinLen = 1 << 20   // smaller is an error page or a broken download
	updateMaxLen = 200 << 20 // far larger than ReoMan will ever be
)

type releaseInfo struct {
	Version string `json:"version"`
	Notes   string `json:"notes_url,omitempty"`
	asset   string
	url     string
	sha256  string
}

type updater struct {
	mu         sync.Mutex
	latest     *releaseInfo // newer release, nil if none (known)
	checked    time.Time
	lastErr    string
	installing bool
}

// releaseVariant is the end of the release file name for this platform.
func releaseVariant() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "win-x64.exe"
	case "windows/arm64":
		return "win-arm64.exe"
	case "darwin/amd64":
		return "macos-x64"
	case "darwin/arm64":
		return "macos-arm64"
	case "linux/amd64":
		return "linux-x86_64"
	case "linux/arm64":
		return "linux-aarch64"
	case "linux/arm":
		return "linux-armv7"
	}
	return ""
}

// canSelfUpdate: a released build on a platform where the file can be swapped.
func canSelfUpdate() bool {
	return version != "dev" && releaseVariant() != "" && runtime.GOOS != "darwin"
}

var versionRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	m := versionRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return v, false
	}
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func newerVersion(a, b string) bool {
	va, ok1 := parseVersion(a)
	vb, ok2 := parseVersion(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

func fromGitHub(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "github.com" || h == "api.github.com" || strings.HasSuffix(h, ".githubusercontent.com")
}

var githubClient = &http.Client{
	Timeout: 5 * time.Minute,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || !fromGitHub(req.URL.String()) {
			return fmt.Errorf("Weiterleitung weg von GitHub: %s", req.URL.Host)
		}
		return nil
	},
}

func githubGet(ctx context.Context, raw, accept string, limit int64) ([]byte, error) {
	if !fromGitHub(raw) {
		return nil, fmt.Errorf("keine GitHub-Adresse: %s", raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ReoMan/"+version)
	req.Header.Set("Accept", accept)
	res, err := githubClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errNoRelease
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub antwortet %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("Antwort zu gross")
	}
	return data, nil
}

var errNoRelease = errors.New("noch keine Version veroeffentlicht")

// check asks GitHub for the newest release.
func (u *updater) check(ctx context.Context) (*releaseInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	rel, err := latestRelease(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.checked = time.Now()
	if err != nil {
		u.lastErr = err.Error()
		return nil, err
	}
	u.lastErr = ""
	u.latest = rel
	return rel, nil
}

func latestRelease(ctx context.Context) (*releaseInfo, error) {
	data, err := githubGet(ctx, "https://api.github.com/repos/"+updateRepo+"/releases/latest", "application/vnd.github+json", 1<<20)
	if err != nil {
		return nil, err
	}
	var rel struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		HTMLURL    string `json:"html_url"`
		Assets     []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(data, &rel); err != nil {
		return nil, err
	}
	if rel.Draft || rel.Prerelease || !newerVersion(rel.Tag, version) {
		return nil, nil
	}
	v := strings.TrimPrefix(rel.Tag, "v")
	info := &releaseInfo{Version: v}
	if fromGitHub(rel.HTMLURL) {
		info.Notes = rel.HTMLURL
	}
	want := "ReoMan-" + v + "-" + releaseVariant()
	for _, a := range rel.Assets {
		if a.Name == want && fromGitHub(a.URL) && strings.HasPrefix(a.Digest, "sha256:") {
			info.asset, info.url, info.sha256 = a.Name, a.URL, strings.ToLower(a.Digest[len("sha256:"):])
		}
	}
	return info, nil
}

// download fetches the program and makes sure it is complete and genuine.
func download(ctx context.Context, rel *releaseInfo) ([]byte, error) {
	if rel.url == "" {
		return nil, fmt.Errorf("Version %s enthaelt kein Programm fuer dieses System", rel.Version)
	}
	data, err := githubGet(ctx, rel.url, "application/octet-stream", updateMaxLen)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != rel.sha256 {
		return nil, errors.New("Pruefsumme stimmt nicht, Update nicht installiert")
	}
	if len(data) < updateMinLen || !nativeProgram(data) {
		return nil, errors.New("Download ist kein vollstaendiges Programm fuer dieses System")
	}
	return data, nil
}

func nativeProgram(b []byte) bool {
	switch runtime.GOOS {
	case "windows":
		return bytes.HasPrefix(b, []byte("MZ"))
	case "linux":
		return bytes.HasPrefix(b, []byte("\x7fELF"))
	}
	return false
}

// install replaces the program file. A running program can be renamed (also
// on Windows), so the old one is moved aside and removed after the restart.
func install(data []byte) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	newFile, oldFile := exe+".new", exe+".old"
	if err := os.WriteFile(newFile, data, 0o755); err != nil {
		return "", err
	}
	os.Remove(oldFile)
	if err := os.Rename(exe, oldFile); err != nil {
		os.Remove(newFile)
		return "", err
	}
	if err := os.Rename(newFile, exe); err != nil {
		os.Rename(oldFile, exe) // put the old program back
		return "", err
	}
	return exe, nil
}

// cleanupUpdate removes what a previous update left behind. The old program
// may still be running for a moment, so retry for a while.
func cleanupUpdate() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	os.Remove(exe + ".new")
	old := exe + ".old"
	for range 30 {
		if err := os.Remove(old); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(time.Second)
	}
}

// ---- in the app -------------------------------------------------------------

// inUse: somebody is watching or listening, so do not restart on our own.
func (a *app) inUse() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range a.cams {
		if c.src != nil && c.src.inUse() {
			return true
		}
	}
	return false
}

// updateLoop looks for a new version after the start and then twice a day.
// A new version is only shown (one click installs it); with auto_update on
// (off by default) it is installed once nobody is watching.
func (a *app) updateLoop() {
	if version == "dev" {
		return
	}
	go cleanupUpdate()
	time.Sleep(time.Minute)
	for {
		rel, err := a.upd.check(context.Background())
		switch {
		case err != nil && !errors.Is(err, errNoRelease):
			log.Printf("Update-Pruefung: %v", err)
		case rel != nil:
			log.Printf("Neue Version %s verfuegbar", rel.Version)
		}
		wait := 12 * time.Hour
		if rel != nil && canSelfUpdate() && a.cfg.autoUpdate() {
			if !a.inUse() {
				if err := a.installUpdate(rel); err != nil {
					log.Printf("Automatisches Update fehlgeschlagen: %v", err)
				}
			}
			wait = 10 * time.Minute // try again when nobody is watching
		}
		time.Sleep(wait)
	}
}

func (a *app) installUpdate(rel *releaseInfo) error {
	a.upd.mu.Lock()
	if a.upd.installing {
		a.upd.mu.Unlock()
		return errors.New("Update laeuft bereits")
	}
	a.upd.installing = true
	a.upd.mu.Unlock()
	defer func() { a.upd.mu.Lock(); a.upd.installing = false; a.upd.mu.Unlock() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	data, err := download(ctx, rel)
	if err != nil {
		return err
	}
	exe, err := install(data)
	if err != nil {
		return err
	}
	log.Printf("Update auf %s installiert, starte neu …", rel.Version)
	go func() {
		time.Sleep(500 * time.Millisecond) // let the answer reach the browser
		a.restart(exe)
	}()
	return nil
}

// restart closes the web server and starts the new program in its place.
func (a *app) restart(exe string) {
	if a.srv != nil {
		a.srv.Close()
	}
	if err := restartProgram(exe); err != nil {
		log.Fatalf("Neustart fehlgeschlagen, bitte von Hand starten: %v", err)
	}
	os.Exit(0)
}

type updateJSON struct {
	Version   string       `json:"version"`
	CanUpdate bool         `json:"can_update"`
	Auto      bool         `json:"auto"` // installs new versions on its own
	Latest    *releaseInfo `json:"latest"`
	Error     string       `json:"error,omitempty"`
	Checked   string       `json:"checked,omitempty"`
}

func (a *app) updateStatus() updateJSON {
	auto := a.cfg.autoUpdate()
	a.upd.mu.Lock()
	defer a.upd.mu.Unlock()
	s := updateJSON{Version: version, CanUpdate: canSelfUpdate(), Auto: auto, Latest: a.upd.latest, Error: a.upd.lastErr}
	if !a.upd.checked.IsZero() {
		s.Checked = a.upd.checked.Format("02.01.2006 15:04")
	}
	return s
}

func (a *app) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if version == "dev" {
		http.Error(w, "Selbst gebaute Testversion, keine Updates", http.StatusBadRequest)
		return
	}
	if _, err := a.upd.check(r.Context()); err != nil && !errors.Is(err, errNoRelease) {
		http.Error(w, "Update-Pruefung fehlgeschlagen: "+err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, a.updateStatus())
}

// handleUpdateAuto switches automatic installing on or off.
func (a *app) handleUpdateAuto(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		http.Error(w, "ungültige Anfrage", http.StatusBadRequest)
		return
	}
	if err := a.cfg.setAutoUpdate(body.On); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	log.Printf("Automatische Updates: %v", body.On)
	writeJSON(w, a.updateStatus())
}

func (a *app) handleUpdateInstall(w http.ResponseWriter, _ *http.Request) {
	a.upd.mu.Lock()
	rel := a.upd.latest
	a.upd.mu.Unlock()
	if rel == nil || !canSelfUpdate() {
		http.Error(w, "kein Update verfuegbar", http.StatusBadRequest)
		return
	}
	if err := a.installUpdate(rel); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]string{"version": rel.Version})
}
