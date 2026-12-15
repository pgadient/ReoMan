package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"time"
)

// "Start with the computer", switched on the settings page:
//
//	Windows  a Windows service with its own account (NT SERVICE\ReoMan), also
//	         without anyone signed in. Setting it up needs administrator rights,
//	         so Windows asks once on the computer.
//	macOS    a LaunchAgent: starts in the background when the user signs in.
//	Linux    a systemd service (system-wide when ReoMan runs as root,
//	         otherwise for this user, with "linger" so it starts at boot).
//
// The OS-specific parts are in autostart_<os>.go.

type autostartStatus struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Kind      string `json:"kind,omitempty"`    // windows-service, launchd, systemd, systemd-user
	Managed   bool   `json:"managed,omitempty"` // this process was started by the service
	Note      string `json:"note,omitempty"`    // e.g. "next-login", "no-linger"
}

// result of switching: restart means this process makes room for the
// service, which takes over the port.
type autostartResult struct {
	autostartStatus
	OK      bool   `json:"ok"`
	Restart bool   `json:"restart,omitempty"`
	Error   string `json:"error,omitempty"` // "cancelled" or a message
}

var errCancelled = errors.New("cancelled")

func (a *app) handleAutostart(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, a.autostartStatus())
}

func (a *app) handleAutostartSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		http.Error(w, "ungültige Anfrage", http.StatusBadRequest)
		return
	}
	res := autostartResult{OK: true}
	var err error
	if body.On {
		res.Restart, err = a.enableAutostart()
	} else {
		err = a.disableAutostart()
	}
	if err != nil {
		res.OK, res.Error = false, err.Error()
		log.Printf("Autostart: %v", err)
	}
	res.autostartStatus = a.autostartStatus()
	writeJSON(w, res)
	if res.Restart {
		log.Printf("Autostart eingerichtet - der Dienst uebernimmt, dieses Fenster schliesst sich")
		go func() {
			time.Sleep(time.Second)
			a.srv.Close()
			os.Exit(0)
		}()
	}
}
