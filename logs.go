package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// The "Report bug" button: versions, devices, cameras and the end of
// server.log and client.log as one text, without passwords.

const (
	logTailServer = 300 // lines
	logTailClient = 120
)

func systemSummary() string {
	return fmt.Sprintf("ReoMan %s · %s/%s · %s", version, runtime.GOOS, runtime.GOARCH, runtime.Version())
}

// tailLines returns the last n lines of a file (reads at most the last 256 KB).
func tailLines(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return "(" + err.Error() + ")"
	}
	defer f.Close()
	const max = 256 << 10
	if st, err := f.Stat(); err == nil && st.Size() > max {
		f.Seek(-max, io.SeekEnd) //nolint:errcheck
	}
	b, _ := io.ReadAll(f)
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

var (
	urlCreds  = regexp.MustCompile(`(\w+://)[^/@\s]+@`)
	keyValues = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token)=[^&\s"]+`)
)

// redact removes the device passwords and anything that looks like credentials.
func (a *app) redact(s string) string {
	a.cfg.mu.Lock()
	var secrets []string
	for _, d := range a.cfg.Devices {
		if len(d.Password) >= 3 {
			secrets = append(secrets, d.Password)
		}
	}
	a.cfg.mu.Unlock()
	for _, p := range secrets {
		s = strings.ReplaceAll(s, p, "***")
	}
	s = urlCreds.ReplaceAllString(s, "${1}***@")
	return keyValues.ReplaceAllString(s, "${1}=***")
}

func (a *app) handleLogs(w http.ResponseWriter, _ *http.Request) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nffmpeg: %v · auto_update: %v\n\nGeräte:\n", systemSummary(), a.ffmpeg != "", a.cfg.autoUpdate())

	a.mu.Lock()
	devs := make([]deviceJSON, 0, len(a.devices))
	for _, d := range a.devices {
		devs = append(devs, d.json())
	}
	cams := make([]cameraJSON, 0, len(a.cams))
	for _, c := range a.cams {
		cc := *c
		cams = append(cams, cameraJSON{&cc, c.src.Status()})
	}
	a.mu.Unlock()

	sort.Slice(devs, func(i, j int) bool { return devs[i].Host < devs[j].Host })
	for _, d := range devs {
		fmt.Fprintf(&b, "  %s %q ok=%v", d.Host, d.Name, d.OK)
		if d.Info != nil {
			fmt.Fprintf(&b, " %s %s channels=%d fw=%s", d.Info.Type, d.Info.Model, d.Info.Channels, d.Info.Firmware)
		}
		if d.Error != "" {
			fmt.Fprintf(&b, " error=%q", d.Error)
		}
		b.WriteString("\n")
	}

	b.WriteString("\nKameras:\n")
	sort.Slice(cams, func(i, j int) bool { return cams[i].ID < cams[j].ID })
	for _, c := range cams {
		fmt.Fprintf(&b, "  %s %q online=%v live=%v sleeping=%v keep_alive=%v viewers=%d", c.ID, c.Name, c.Online, c.Live, c.Sleeping, c.KeepAlive, c.Viewers)
		if c.Battery != nil {
			fmt.Fprintf(&b, " battery=%+v", *c.Battery)
		}
		if c.Error != "" {
			fmt.Fprintf(&b, " error=%q", c.Error)
		}
		b.WriteString("\n")
	}

	dir := filepath.Dir(a.cfg.path)
	fmt.Fprintf(&b, "\nServer-Log:\n%s\n", tailLines(filepath.Join(dir, "server.log"), logTailServer))
	clientLogMu.Lock()
	fmt.Fprintf(&b, "\nBrowser-Log:\n%s\n", tailLines(a.clientLogPath(), logTailClient))
	clientLogMu.Unlock()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, a.redact(b.String())) //nolint:errcheck
}
