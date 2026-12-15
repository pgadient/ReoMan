package main

import (
	"log"
	"os/exec"
)

// desktopStartup: on the first start (no password yet) open the page that
// asks for one in the browser. Not as a service: it has no desktop.
func desktopStartup(cfg *Config, setup bool) {
	if !setup || runningAsService() {
		return
	}
	// url.dll hands the address to the default browser, without a console window
	if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", localURL(cfg.Listen)).Start(); err != nil {
		log.Printf("Browser oeffnen: %v", err)
	}
}

func startupProblem(string, error) {}
