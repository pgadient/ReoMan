package main

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// macOS: ReoMan ships as ReoMan.app. The program then sits in
// ReoMan.app/Contents/MacOS, which a new version replaces as a whole, so the
// settings live in ~/Library/Application Support/ReoMan instead of next to it.
func inAppBundle(exe string) bool {
	return runtime.GOOS == "darwin" && strings.HasSuffix(filepath.ToSlash(filepath.Dir(exe)), ".app/Contents/MacOS")
}

// defaultConfigPath: config.json next to the program, or in Application
// Support for the Mac app.
func defaultConfigPath(exe string) string {
	if inAppBundle(exe) {
		if home, err := os.UserHomeDir(); err == nil {
			dir := filepath.Join(home, "Library", "Application Support", "ReoMan")
			if os.MkdirAll(dir, 0o700) == nil {
				return filepath.Join(dir, "config.json")
			}
		}
	}
	return filepath.Join(filepath.Dir(exe), "config.json")
}

// localURL: the address of the web page on this computer, e.g. for ":8080".
func localURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://localhost:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}
