package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

// device is a configured Reolink NVR or camera and its last known state.
type device struct {
	cfg    DeviceConfig
	client *reolinkClient

	mu        sync.Mutex
	info      *DevInfo
	err       string
	channels  []Channel
	battery   map[int]*Battery
	batteryAt time.Time
}

type deviceJSON struct {
	Host  string   `json:"host"`
	Name  string   `json:"name"`
	User  string   `json:"user"`
	OK    bool     `json:"ok"`
	Error string   `json:"error,omitempty"`
	Info  *DevInfo `json:"info,omitempty"`
}

func (d *device) json() deviceJSON {
	d.mu.Lock()
	defer d.mu.Unlock()
	name := d.cfg.Name
	if name == "" && d.info != nil {
		name = d.info.Name
	}
	return deviceJSON{Host: d.cfg.Host, Name: name, User: d.cfg.User, OK: d.err == "" && d.info != nil, Error: d.err, Info: d.info}
}

// poll refreshes device info, channels and (every 5 minutes) battery levels.
func (d *device) poll() {
	if d.cfg.SealErr != "" {
		d.mu.Lock()
		d.err = d.cfg.SealErr
		d.mu.Unlock()
		return
	}
	info, err := d.client.DevInfo()
	var chans []Channel
	if err == nil {
		chans, err = d.client.Channels(info)
	}

	d.mu.Lock()
	if err != nil {
		d.err = err.Error()
		d.mu.Unlock()
		return
	}
	d.err, d.info, d.channels = "", &info, chans
	due := time.Since(d.batteryAt) > 5*time.Minute
	if due {
		d.batteryAt = time.Now()
	}
	d.mu.Unlock()
	if !due {
		return
	}

	withBattery, err := d.client.BatteryChannels()
	if err != nil {
		return
	}
	battery := map[int]*Battery{}
	for _, c := range chans {
		if c.Online && withBattery[c.Number] {
			if b, err := d.client.Battery(c.Number); err == nil {
				battery[c.Number] = b
			}
		}
	}
	d.mu.Lock()
	d.battery = battery
	d.mu.Unlock()
}

// ---- HTTP API ------------------------------------------------------------

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

func (a *app) handleDevices(w http.ResponseWriter, _ *http.Request) {
	a.mu.Lock()
	list := make([]deviceJSON, 0, len(a.devices))
	for _, d := range a.devices {
		list = append(list, d.json())
	}
	a.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].Host < list[j].Host })
	writeJSON(w, list)
}

type deviceForm struct {
	Host     string `json:"host"`
	Name     string `json:"name"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// form reads and validates a device form. An empty password keeps the stored one.
func (a *app) form(r *http.Request) (DeviceConfig, error) {
	var f deviceForm
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4096)).Decode(&f); err != nil {
		return DeviceConfig{}, errors.New("ungültige Anfrage")
	}
	f.Host = strings.TrimSpace(f.Host)
	if !privateHost(f.Host) {
		return DeviceConfig{}, errors.New("Adresse muss im Heimnetz liegen (z. B. 192.168.1.20)")
	}
	if f.User == "" {
		f.User = "admin"
	}
	d := DeviceConfig{Host: f.Host, Name: strings.TrimSpace(f.Name), User: f.User, Password: f.Password}
	a.cfg.mu.Lock()
	if old := a.cfg.device(f.Host); old != nil {
		d.RTSPPort = old.RTSPPort
		if d.Password == "" && d.User == old.User {
			d.Password = old.Password
		}
	}
	a.cfg.mu.Unlock()
	return d, nil
}

type testResult struct {
	OK    bool     `json:"ok"`
	Error string   `json:"error,omitempty"`
	Info  *DevInfo `json:"info,omitempty"`
}

func testDevice(d DeviceConfig) testResult {
	info, err := newReolinkClient(d).DevInfo()
	if err != nil {
		msg := err.Error()
		var ne net.Error
		if errors.As(err, &ne) || strings.Contains(msg, "connect") {
			msg = "Gerät nicht erreichbar – IP prüfen, und ob HTTP/HTTPS am Gerät aktiviert ist"
		}
		return testResult{Error: msg}
	}
	return testResult{OK: true, Info: &info}
}

func (a *app) handleDeviceTest(w http.ResponseWriter, r *http.Request) {
	d, err := a.form(r)
	if err != nil {
		writeJSON(w, testResult{Error: err.Error()})
		return
	}
	writeJSON(w, testDevice(d))
}

func (a *app) handleDeviceSave(w http.ResponseWriter, r *http.Request) {
	d, err := a.form(r)
	if err != nil {
		writeJSON(w, testResult{Error: err.Error()})
		return
	}
	res := testDevice(d)
	if !res.OK {
		writeJSON(w, res)
		return
	}
	if err := a.cfg.putDevice(d); err != nil {
		writeJSON(w, testResult{Error: "Speichern fehlgeschlagen: " + err.Error()})
		return
	}
	a.refreshCameras()
	writeJSON(w, res)
}

func (a *app) handleDeviceDelete(w http.ResponseWriter, r *http.Request) {
	if err := a.cfg.removeDevice(r.PathValue("host")); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.refreshCameras()
	writeJSON(w, map[string]bool{"ok": true})
}

func (a *app) handleScan(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	subnets := localSubnets()
	found := scanNetwork(ctx, subnets)

	a.cfg.mu.Lock()
	for i := range found {
		found[i].Configured = a.cfg.device(found[i].Host) != nil
	}
	a.cfg.mu.Unlock()
	names := make([]string, len(subnets))
	for i, s := range subnets {
		names[i] = s.String()
	}
	writeJSON(w, map[string]any{"subnets": names, "found": found})
}

// ---- network scan --------------------------------------------------------

type scanResult struct {
	Host       string `json:"host"`
	Reolink    bool   `json:"reolink"` // answered the Reolink HTTP API
	Configured bool   `json:"configured"`
}

// scanNetwork looks for Reolink devices in the local /24 networks. Reolink
// devices listen on TCP port 9000 (their own "Baichuan" protocol) and usually
// 554 (RTSP); hits are confirmed via the HTTP API without logging in.
func scanNetwork(ctx context.Context, subnets []netip.Prefix) []scanResult {
	var hosts []netip.Addr
	for _, p := range subnets {
		for a := p.Masked().Addr().Next(); p.Contains(a); a = a.Next() {
			if p.Contains(a.Next()) { // skip the broadcast address
				hosts = append(hosts, a)
			}
		}
	}

	var mu sync.Mutex
	found := []scanResult{}
	sem := make(chan struct{}, 256)
	var wg sync.WaitGroup
	for _, h := range hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func(h netip.Addr) {
			defer wg.Done()
			defer func() { <-sem }()
			rtsp := make(chan bool, 1)
			go func() { rtsp <- portOpen(ctx, h, 554) }()
			media := portOpen(ctx, h, 9000)
			if !<-rtsp && !media {
				return
			}
			res := scanResult{Host: h.String(), Reolink: isReolinkAPI(h.String())}
			if !media && !res.Reolink {
				return // some other RTSP device
			}
			mu.Lock()
			found = append(found, res)
			mu.Unlock()
		}(h)
	}
	wg.Wait()
	sort.Slice(found, func(i, j int) bool {
		return netip.MustParseAddr(found[i].Host).Less(netip.MustParseAddr(found[j].Host))
	})
	return found
}

func portOpen(ctx context.Context, h netip.Addr, port uint16) bool {
	d := net.Dialer{Timeout: 600 * time.Millisecond}
	c, err := d.DialContext(ctx, "tcp", netip.AddrPortFrom(h, port).String())
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// isReolinkAPI asks for device info without logging in; a Reolink device
// answers with its typical JSON error ("please login first"). No login is
// attempted, so this never counts as a failed login on the device.
func isReolinkAPI(host string) bool {
	c := newReolinkClient(DeviceConfig{Host: host})
	c.http.Timeout = 3 * time.Second
	for _, scheme := range []string{"https", "http"} {
		_, err := c.post(scheme, "GetDevInfo", "", nil)
		var ae *apiError
		if err == nil || errors.As(err, &ae) {
			return true
		}
	}
	return false
}

// localSubnets returns the private IPv4 networks of this computer, limited to
// /20 (4094 addresses) each and to at most 4 networks.
func localSubnets() []netip.Prefix {
	var out []netip.Prefix
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(ipn.IP.To4())
			if !ok || !ip.IsPrivate() {
				continue
			}
			bits, _ := ipn.Mask.Size()
			if bits < 20 {
				bits = 24 // very large network: only the part around this computer
			}
			p := netip.PrefixFrom(ip, bits).Masked()
			dup := false
			for _, o := range out {
				dup = dup || o == p
			}
			if !dup && len(out) < 4 {
				out = append(out, p)
			}
		}
	}
	return out
}

// privateHost reports whether host is an address (or a name resolving to an
// address) in a private network, so the server can't be used to reach the internet.
func privateHost(host string) bool {
	if host == "" || strings.ContainsAny(host, "/?#@ :") {
		return false
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		a, ok := netip.AddrFromSlice(ip)
		if !ok {
			return false
		}
		a = a.Unmap()
		if !(a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || cgnat.Contains(a)) {
			return false
		}
	}
	return true
}

// csrfGuard requires a custom header on state-changing requests. Browsers
// can't send it cross-site without permission, which blocks forged requests.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-ReoMan") != "1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
