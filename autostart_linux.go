package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
)

// Linux: a systemd service. Run as root, it is a system service; otherwise a
// user service with "linger", so it starts at boot without anyone signed in.

const systemdUnit = "reoman.service"

func systemdSystem() bool { return os.Geteuid() == 0 }

func systemdUnitPath() string {
	if systemdSystem() {
		return filepath.Join("/etc/systemd/system", systemdUnit)
	}
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "systemd", "user", systemdUnit)
}

func systemctl(args ...string) error {
	if !systemdSystem() {
		args = append([]string{"--user"}, args...)
	}
	out, err := exec.Command("systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

func autostartStartup(*Config) {}
func startServiceHandler()     {}

func runServiceCommand(string, string, string) int {
	fmt.Fprintln(os.Stderr, "-service gibt es nur unter Windows")
	return 2
}

func (a *app) autostartStatus() autostartStatus {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return autostartStatus{}
	}
	st := autostartStatus{Supported: true, Kind: "systemd-user", Managed: os.Getenv("INVOCATION_ID") != ""}
	if systemdSystem() {
		st.Kind = "systemd"
	}
	_, err := os.Stat(systemdUnitPath())
	st.Enabled = err == nil
	if st.Enabled && !systemdSystem() && !lingering() {
		st.Note = "no-linger"
	}
	return st
}

func lingering() bool {
	u, err := user.Current()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join("/var/lib/systemd/linger", u.Username))
	return err == nil
}

// systemd quoting: paths in double quotes, "%" doubled
func unitQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(s) + `"`
}

func (a *app) enableAutostart() (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	cfgPath, _ := filepath.Abs(a.cfg.path)
	target := "default.target"
	if systemdSystem() {
		target = "multi-user.target"
	}
	unit := `[Unit]
Description=ReoMan (Reolink-Kameras im Browser)
Wants=network-online.target
After=network-online.target

[Service]
ExecStart=` + unitQuote(exe) + ` -config ` + unitQuote(cfgPath) + `
WorkingDirectory=` + unitQuote(filepath.Dir(cfgPath)) + `
Restart=on-failure
RestartSec=3

[Install]
WantedBy=` + target + `
`
	path := systemdUnitPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, []byte(unit), 0o644); err != nil {
		return false, err
	}
	if err := systemctl("daemon-reload"); err != nil {
		return false, err
	}
	if err := systemctl("enable", systemdUnit); err != nil {
		return false, err
	}
	if !systemdSystem() && !lingering() {
		if u, err := user.Current(); err == nil {
			exec.Command("loginctl", "enable-linger", u.Username).Run() //nolint:errcheck
		}
	}
	// start it now; this process then makes room for it
	if err := systemctl("start", systemdUnit); err != nil {
		return false, err
	}
	return true, nil
}

// disableAutostart removes the unit. A running ReoMan keeps running until the
// computer restarts.
func (a *app) disableAutostart() error {
	path := systemdUnitPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	systemctl("disable", systemdUnit) //nolint:errcheck
	if err := os.Remove(path); err != nil {
		return err
	}
	return systemctl("daemon-reload")
}
