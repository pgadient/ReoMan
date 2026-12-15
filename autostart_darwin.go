package main

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// macOS: a LaunchAgent starts ReoMan in the background when the user signs in,
// and again after a crash. No administrator rights needed.

const launchdLabel = "io.github.pgadient.reoman"

func launchAgentPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")
}

func autostartStartup(*Config) {}
func startServiceHandler()     {}

func runServiceCommand(string, string, string) int {
	fmt.Fprintln(os.Stderr, "-service gibt es nur unter Windows")
	return 2
}

func (a *app) autostartStatus() autostartStatus {
	_, err := os.Stat(launchAgentPath())
	return autostartStatus{Supported: true, Enabled: err == nil, Kind: "launchd",
		Managed: os.Getenv("XPC_SERVICE_NAME") == launchdLabel}
}

func xmlText(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s)) //nolint:errcheck
	return b.String()
}

func (a *app) enableAutostart() (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	cfgPath, _ := filepath.Abs(a.cfg.path)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + launchdLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + xmlText(exe) + `</string>
		<string>-config</string>
		<string>` + xmlText(cfgPath) + `</string>
	</array>
	<key>WorkingDirectory</key><string>` + xmlText(filepath.Dir(cfgPath)) + `</string>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
	<key>ProcessType</key><string>Background</string>
</dict>
</plist>
`
	path := launchAgentPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
		return false, err
	}
	// start it now; this process then makes room for it
	out, err := exec.Command("launchctl", "bootstrap", fmt.Sprintf("gui/%d", os.Getuid()), path).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("eingerichtet, startet ab der naechsten Anmeldung (launchctl: %s)", strings.TrimSpace(string(out)))
	}
	return true, nil
}

// disableAutostart removes the LaunchAgent. A running ReoMan keeps running
// until the user signs out.
func (a *app) disableAutostart() error {
	if err := os.Remove(launchAgentPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
