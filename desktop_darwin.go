package main

import (
	"log"
	"os"
	"os/exec"
	"strings"
)

// The Mac app has no window: started from the Finder, it opens the web page in
// the browser (on the first start the page that asks for the password). Not when\r\n// launchd starts it at sign-in (see autostart_darwin.go).
func desktopStartup(cfg *Config, _ bool) {
	exe, _ := os.Executable()
	if !inAppBundle(exe) || os.Getenv("XPC_SERVICE_NAME") == launchdLabel {
		return
	}
	if err := exec.Command("open", localURL(cfg.Listen)).Start(); err != nil {
		log.Printf("Browser oeffnen: %v", err)
	}
}

// startupProblem: without a terminal nobody would read the error. Show it in a
// message box and open config.json in TextEdit (e.g. to enter the password).
func startupProblem(cfgPath string, err error) {
	exe, _ := os.Executable()
	if !inAppBundle(exe) {
		return
	}
	if _, statErr := os.Stat(cfgPath); statErr == nil {
		exec.Command("open", "-e", cfgPath).Start() //nolint:errcheck
	}
	msg := err.Error() + "\n\nconfig.json speichern und ReoMan nochmals öffnen."
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(msg)
	exec.Command("osascript", "-e",
		`display dialog "`+esc+`" with title "ReoMan" buttons {"OK"} default button 1 with icon caution`).Run() //nolint:errcheck
}
