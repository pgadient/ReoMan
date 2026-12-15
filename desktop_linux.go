package main

import (
	"bytes"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Linux desktop (e.g. Ubuntu): put ReoMan with its icon into the app menu, the
// way an installed app appears. Only for a user in a graphical session; not for
// root, and not under systemd (autostart), where nobody uses a menu.
// Written again when the program has moved; nothing else is touched.
func desktopStartup(cfg *Config, setup bool) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return
	}
	if os.Geteuid() == 0 || os.Getenv("INVOCATION_ID") != "" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		data = filepath.Join(home, ".local", "share")
	}

	icon, err := webFS.ReadFile("web/icons/icon-512.png")
	if err != nil {
		return
	}
	changed := writeIfChanged(filepath.Join(data, "icons", "hicolor", "512x512", "apps", "reoman.png"), icon, 0o644)

	entry := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=ReoMan\n" +
		"Comment=Reolink-Kameras im Browser, als Babyphone\n" +
		"Exec=" + desktopExec(exe) + "\n" +
		"Icon=reoman\n" +
		// the window shows what ReoMan says (e.g. the address); closing it ends ReoMan
		"Terminal=true\n" +
		"Categories=AudioVideo;Video;Network;\n"
	if writeIfChanged(filepath.Join(data, "applications", "reoman.desktop"), []byte(entry), 0o644) || changed {
		log.Printf("ReoMan im App-Menue eingetragen (%s)", filepath.Join(data, "applications", "reoman.desktop"))
	}
	// first start: open the page that asks for the password
	if setup {
		if err := exec.Command("xdg-open", localURL(cfg.Listen)).Start(); err != nil {
			log.Printf("Browser oeffnen: %v", err)
		}
	}
}

// desktopExec quotes the program path as the Desktop Entry spec asks.
func desktopExec(path string) string {
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)
	return `"` + r.Replace(path) + `"`
}

func writeIfChanged(path string, data []byte, mode os.FileMode) bool {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		log.Printf("%s: %v", path, err)
		return false
	}
	return true
}

func startupProblem(string, error) {}
