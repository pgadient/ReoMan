// reoman shows several Reolink cameras side by side in the browser, with the
// sound of all of them mixed together, and reconnects on its own whenever a
// battery camera goes to sleep.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

type camera struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Device    string   `json:"device,omitempty"`
	Channel   int      `json:"channel,omitempty"`
	Online    bool     `json:"online"`
	Sleeping  bool     `json:"sleeping"`
	Battery   *Battery `json:"battery,omitempty"`
	KeepAlive bool     `json:"keep_alive"`
	src       *Source
}

type app struct {
	cfg    *Config
	auth   *auth
	ffmpeg string

	refreshMu sync.Mutex // one refresh at a time

	mu         sync.Mutex
	devices    map[string]*device
	cams       map[string]*camera
	decoders   map[string]*decoder
	hlsStreams map[string]*hlsStream

	upd updater
	srv *http.Server

	setupCode string     // first start: one-time code for /setup from another device
	setupMu   sync.Mutex // one password setup at a time
}

func main() {
	setupConsole()
	exe, _ := os.Executable()
	cfgPath := flag.String("config", defaultConfigPath(exe), "Pfad zur Konfiguration")
	diag := flag.Bool("diag", false, "Geraete abfragen und Rohdaten ausgeben (ohne Passwoerter), dann beenden")
	probe := flag.String("probe", "", "eine Kamera 40 s lang mitschneiden und messen, z. B. 192.168.1.20#3")
	showVersion := flag.Bool("version", false, "Version anzeigen")
	service := flag.String("service", "", "Windows-Dienst einrichten (install) oder entfernen (uninstall), braucht Administratorrechte")
	result := flag.String("result", "", "intern: Datei fuer die Fehlermeldung von -service")
	trayIcon := flag.Bool("tray", false, "Windows: Symbol im Infobereich der Taskleiste fuer den Dienst")
	flag.Parse()
	if *trayIcon {
		runTray(*cfgPath)
		return
	}
	if *showVersion {
		fmt.Println("ReoMan", version)
		return
	}
	if *service != "" {
		openServerLog(filepath.Dir(*cfgPath))
		os.Exit(runServiceCommand(*service, *cfgPath, *result))
	}

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		startupProblem(*cfgPath, err)
		log.Fatal(err)
	}
	if !*diag && *probe == "" {
		openServerLog(filepath.Dir(*cfgPath))
	}
	if *diag {
		runDiag(cfg)
		return
	}
	if *probe != "" {
		host, ch, _ := strings.Cut(*probe, "#")
		n, _ := strconv.Atoi(ch)
		runProbe(cfg, host, max(n, 1), cfg.Stream, 40)
		return
	}
	autostartStartup(cfg)
	startServiceHandler() // Windows wants an answer within 30 s

	a := &app{
		cfg:      cfg,
		auth:     newAuth(cfg.PasswordHash, filepath.Join(filepath.Dir(*cfgPath), "session.key")),
		ffmpeg:   findFFmpeg(cfg.FFmpeg),
		devices:  map[string]*device{},
		cams:     map[string]*camera{},
		decoders: map[string]*decoder{},
	}
	if a.ffmpeg == "" {
		log.Printf("ffmpeg nicht gefunden - Ton bei gesperrtem Handy ist nicht verfuegbar")
	}
	a.refreshCameras()
	go func() {
		for range time.Tick(30 * time.Second) {
			a.refreshCameras()
		}
	}()

	static, _ := fs.Sub(webFS, "web")
	fileServer := http.FileServer(http.FS(static))
	// always ask before reusing a cached copy, so a new version is used at once
	files := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", `"`+version+`"`)
		fileServer.ServeHTTP(w, r)
	})
	api := func(h http.HandlerFunc) http.Handler { return a.auth.require(h) }
	write := func(h http.HandlerFunc) http.Handler { return a.auth.require(csrfGuard(h)) }

	mux := http.NewServeMux()
	mux.HandleFunc("GET /setup", a.handleSetupPage(static))
	mux.HandleFunc("POST /setup", a.handleSetup)
	mux.HandleFunc("GET /api/setup", a.handleSetupInfo)
	mux.Handle("GET /setup.js", files)
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		if !a.auth.configured() {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, static, "login.html")
	})
	mux.HandleFunc("POST /login", a.auth.handleLogin)
	mux.HandleFunc("POST /logout", a.auth.handleLogout)
	mux.Handle("GET /login.js", files)
	mux.Handle("GET /i18n.js", files)
	mux.Handle("GET /prefs.js", files)
	mux.Handle("GET /style.css", files)
	// icons and manifest without login: browsers fetch them without the cookie,
	// and the login page shows the logo too
	mux.Handle("GET /icons/", files)
	// licenses of the included software (written by scripts/licenses.go)
	mux.Handle("GET /licenses.txt", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		files.ServeHTTP(w, r)
	}))
	mux.Handle("GET /manifest.webmanifest", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		files.ServeHTTP(w, r)
	}))

	mux.Handle("GET /", a.auth.require(files))
	mux.Handle("GET /api/info", api(a.handleInfo))
	mux.Handle("GET /api/cameras", api(a.handleCameras))
	mux.Handle("POST /api/cameras/{id}/keepalive", write(a.handleKeepAlive))
	mux.Handle("GET /api/devices", api(a.handleDevices))
	mux.Handle("POST /api/devices/test", write(a.handleDeviceTest))
	mux.Handle("POST /api/devices", write(a.handleDeviceSave))
	mux.Handle("DELETE /api/devices/{host}", write(a.handleDeviceDelete))
	mux.Handle("GET /api/scan", api(a.handleScan))
	mux.Handle("GET /api/levels", api(a.handleLevels))
	mux.Handle("GET /stream/{id}", api(a.handleStream))
	mux.Handle("GET /hls/{id}/{file}", api(a.handleHLS))
	mux.Handle("GET /audio/mix", api(a.handleMix))
	mux.Handle("POST /api/clientlog", write(a.handleClientLog))
	mux.Handle("GET /api/logs", api(a.handleLogs))
	mux.Handle("POST /api/update/check", write(a.handleUpdateCheck))
	mux.Handle("POST /api/update/install", write(a.handleUpdateInstall))
	mux.Handle("POST /api/update/auto", write(a.handleUpdateAuto))
	mux.Handle("GET /api/autostart", api(a.handleAutostart))
	mux.Handle("POST /api/autostart", write(a.handleAutostartSet))

	var h http.Handler = mux
	h = securityHeaders(h)
	if cfg.LANOnly {
		h = lanOnly(h)
	}

	a.srv = &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}
	ln, err := listen(cfg.Listen)
	if err != nil {
		log.Fatal(err)
	}
	go a.updateLoop()
	log.Printf("ReoMan %s laeuft auf %s (im Browser: http://<IP dieses Computers>:<Port>)", version, cfg.Listen)
	a.startSetup()
	desktopStartup(cfg, !a.auth.configured()) // app menu entry, browser
	if err := a.srv.Serve(ln); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	select {} // closed for a restart after an update
}

// listen waits a little for the port: after an update the old program may
// still hold it for a moment.
// Plain TCP only: Go listens with Multipath TCP on Linux by default, and the
// kernel's MPTCP code has had remote bugs (CVE-2026-80587 and others). ReoMan
// gains nothing from MPTCP in a LAN, so it keeps that code out of reach.
func listen(addr string) (net.Listener, error) {
	var lc net.ListenConfig
	lc.SetMultipathTCP(false)
	for i := 0; ; i++ {
		ln, err := lc.Listen(context.Background(), "tcp", addr)
		if err == nil || i == 20 {
			return ln, err
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// camID gives cameras a stable ID from device and channel, e.g. "192-168-1-20-ch3".
func camID(host string, channel int) string {
	return strings.NewReplacer(".", "-", ":", "-").Replace(host) + "-ch" + strconv.Itoa(channel)
}

// refreshCameras polls all devices and rebuilds the camera list.
func (a *app) refreshCameras() {
	a.refreshMu.Lock()
	defer a.refreshMu.Unlock()

	devCfgs, camCfgs, keepAlive, stream := a.cfg.snapshot()

	// sync device objects with the config
	a.mu.Lock()
	var devs []*device
	for _, dc := range devCfgs {
		d := a.devices[dc.Host]
		if d == nil || d.cfg != dc {
			d = &device{cfg: dc, client: newReolinkClient(dc)}
			a.devices[dc.Host] = d
		}
		devs = append(devs, d)
	}
	for host := range a.devices {
		if !slices.ContainsFunc(devCfgs, func(dc DeviceConfig) bool { return dc.Host == host }) {
			delete(a.devices, host)
		}
	}
	a.mu.Unlock()

	var wg sync.WaitGroup
	for _, d := range devs {
		wg.Add(1)
		go func() { defer wg.Done(); d.poll() }()
	}
	wg.Wait()

	type want struct {
		camera
		url string
	}
	var wants []want
	add := func(d *device, ch Channel, name, stream string) {
		w := want{camera: camera{
			ID: camID(d.cfg.Host, ch.Number), Name: name, Device: d.cfg.Host, Channel: ch.Number,
			Online: ch.Online, Sleeping: ch.Sleeping,
		}, url: rtspURL(d.cfg, ch.Number, stream)}
		d.mu.Lock()
		if b := d.battery[ch.Number]; b != nil {
			bc := *b
			w.Battery = &bc
		}
		d.mu.Unlock()
		wants = append(wants, w)
	}

	if len(camCfgs) > 0 {
		for i, cc := range camCfgs {
			s := cc.Stream
			if s == "" {
				s = stream
			}
			if cc.URL != "" {
				wants = append(wants, want{camera: camera{ID: "cam" + strconv.Itoa(i+1), Name: cc.Name, Online: true}, url: cc.URL})
				continue
			}
			var d *device
			for _, dd := range devs {
				if cc.Device == "" || dd.cfg.Host == cc.Device {
					d = dd
					break
				}
			}
			if d == nil {
				continue
			}
			ch := Channel{Number: cc.Channel, Online: true}
			d.mu.Lock()
			for _, c := range d.channels {
				if c.Number == cc.Channel {
					ch = c
				}
			}
			d.mu.Unlock()
			name := cc.Name
			if name == "" {
				name = ch.Name
			}
			add(d, ch, name, s)
		}
	} else {
		for _, d := range devs {
			d.mu.Lock()
			chans := slices.Clone(d.channels)
			d.mu.Unlock()
			for _, ch := range chans {
				add(d, ch, ch.Name, stream)
			}
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	seen := map[string]bool{}
	for _, w := range wants {
		seen[w.ID] = true
		w.KeepAlive = slices.Contains(keepAlive, w.ID)
		cam := a.cams[w.ID]
		if cam == nil || cam.src.URL != w.url {
			if cam != nil {
				cam.src.SetKeepAlive(false)
			}
			cam = &camera{src: &Source{ID: w.ID, URL: w.url}}
			a.cams[w.ID] = cam
			delete(a.decoders, w.ID)
		}
		src := cam.src
		*cam = w.camera
		cam.src = src
		src.SetName(w.Name)
		src.SetKeepAlive(w.KeepAlive)
	}
	for id, cam := range a.cams {
		if !seen[id] {
			cam.src.SetKeepAlive(false)
			delete(a.cams, id)
			delete(a.decoders, id)
		}
	}
}

func (a *app) handleInfo(w http.ResponseWriter, _ *http.Request) {
	a.mu.Lock()
	n := len(a.devices)
	a.mu.Unlock()
	writeJSON(w, map[string]any{"ffmpeg": a.ffmpeg != "", "devices": n, "update": a.updateStatus(),
		"system": systemSummary(), "support_email": a.cfg.supportEmail()})
}

type cameraJSON struct {
	*camera
	SourceStatus
}

func (a *app) handleCameras(w http.ResponseWriter, _ *http.Request) {
	a.mu.Lock()
	list := make([]cameraJSON, 0, len(a.cams))
	for _, c := range a.cams {
		cc := *c
		list = append(list, cameraJSON{&cc, c.src.Status()})
	}
	a.mu.Unlock()
	sort.Slice(list, func(i, j int) bool {
		if list[i].Device != list[j].Device {
			return list[i].Device < list[j].Device
		}
		if list[i].Channel != list[j].Channel {
			return list[i].Channel < list[j].Channel
		}
		return list[i].ID < list[j].ID
	})
	writeJSON(w, list)
}

func (a *app) handleKeepAlive(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		http.Error(w, "ungültige Anfrage", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	a.mu.Lock()
	cam := a.cams[id]
	if cam != nil {
		cam.KeepAlive = body.On
		cam.src.SetKeepAlive(body.On)
	}
	a.mu.Unlock()
	if cam == nil {
		http.NotFound(w, r)
		return
	}
	if err := a.cfg.setKeepAlive(id, body.On); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// handleStream sends the camera as an endless fragmented MP4 stream. The codec
// string for MediaSource is passed in the X-Codecs header.
func (a *app) handleStream(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cam := a.cams[r.PathValue("id")]
	a.mu.Unlock()
	if cam == nil {
		http.NotFound(w, r)
		return
	}

	v := cam.src.Subscribe()
	defer cam.src.Unsubscribe(v)

	var first chunk
	select {
	case c, ok := <-v.ch:
		if !ok {
			http.Error(w, "stream unterbrochen", http.StatusServiceUnavailable)
			return
		}
		first = c
	case <-time.After(25 * time.Second):
		http.Error(w, "kamera antwortet nicht", http.StatusGatewayTimeout)
		return
	case <-r.Context().Done():
		return
	}

	flusher, _ := w.(http.Flusher)
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Codecs", first.codecs)
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(first.data); err != nil {
		return
	}
	if flusher != nil {
		flusher.Flush()
	}

	for {
		select {
		case c, ok := <-v.ch:
			if !ok {
				return
			}
			rc.SetWriteDeadline(time.Now().Add(10 * time.Second)) //nolint:errcheck
			if _, err := w.Write(c.data); err != nil {
				return
			}
			// flush only when the queue is drained, to batch small fragments
			if len(v.ch) == 0 && flusher != nil {
				flusher.Flush()
			}
		case <-r.Context().Done():
			return
		}
	}
}
